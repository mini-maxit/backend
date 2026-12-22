/*
 * Script to fill a development database with users, groups, tasks, contests and submissions.
 * It uses the same environment variables as the backend. See README.md.
 */
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/mini-maxit/backend/internal/config"
	"github.com/mini-maxit/backend/internal/database"
	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/filestorage"
	"github.com/mini-maxit/backend/package/queue"
	"github.com/mini-maxit/backend/package/repository"
	"github.com/mini-maxit/backend/package/service"
	"github.com/mini-maxit/backend/package/utils"
)

type options struct {
	admins, teachers, students           int
	groups, groupSize                    int
	tasks                                int
	contests, contestTasks, participants int
	taskSubmissions, contestSubmissions  int
	password, fixtures                   string
}

func parseOptions() (options, error) {
	var o options
	counts := []struct {
		value *int
		name  string
		def   int
		usage string
	}{
		{&o.admins, "admins", 1, "number of admins"},
		{&o.teachers, "teachers", 2, "number of teachers"},
		{&o.students, "students", 20, "number of students"},
		{&o.groups, "groups", 2, "number of groups"},
		{&o.groupSize, "group-size", 10, "students in each group"},
		{&o.tasks, "tasks", 4, "number of tasks"},
		{&o.contests, "contests", 2, "number of contests"},
		{&o.contestTasks, "contest-tasks", 2, "tasks in each contest, at most the tasks its teacher owns"},
		{&o.participants, "participants", 10, "students in each contest"},
		{&o.taskSubmissions, "task-submissions", 4, "submissions outside contests, sent by the task's teacher"},
		{&o.contestSubmissions, "contest-submissions", 20, "submissions in contests, sent by participants"},
	}
	for _, c := range counts {
		flag.IntVar(c.value, c.name, c.def, c.usage)
	}
	flag.StringVar(&o.password, "password", "", "password of every generated user (required)")
	flag.StringVar(&o.fixtures, "fixtures", "cmd/generate-test-data/fixtures",
		"folder with <task>.zip archives and <task>.<language extension> solutions")
	flag.Parse()

	for _, c := range counts {
		if *c.value < 0 {
			return o, fmt.Errorf("-%s cannot be negative", c.name)
		}
	}
	if o.password == "" {
		return o, errors.New("-password is required")
	}
	if o.teachers == 0 && o.groups+o.tasks+o.contests > 0 {
		return o, errors.New("groups, tasks and contests need at least one teacher")
	}
	if o.taskSubmissions > 0 && o.tasks == 0 {
		return o, errors.New("-task-submissions needs tasks")
	}
	if o.contestSubmissions > 0 && (o.tasks == 0 || o.contests == 0 || o.contestTasks == 0 || o.participants == 0 || o.students == 0) {
		return o, errors.New("-contest-submissions needs students, tasks and contests with tasks and participants")
	}
	return o, nil
}

func main() {
	opts, err := parseOptions()
	if err == nil {
		_ = godotenv.Load() // optional, variables that are already set win
		err = run(config.NewConfig(), opts)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to generate test data: %v\n", err)
		os.Exit(1)
	}
}

func run(cfg *config.Config, opts options) error {
	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		return err
	}
	files, err := filestorage.NewFileStorageService(cfg.FileStorageURL, cfg.FileStoragePublicURL, cfg.SignedURLTTLSeconds)
	if err != nil {
		return err
	}
	g := newGenerator(cfg, files, opts)
	// All or nothing: a failed run leaves no rows behind (files already uploaded to file storage stay).
	if err := db.Transaction(g.generate); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "Done. Log in as admin1.%[1]s@test.local, teacher1.%[1]s@test.local or student1.%[1]s@test.local\n", g.run)
	return nil
}

type generator struct {
	options
	run string // makes emails and titles unique, so the script can run many times

	users       repository.UserRepository
	languages   repository.LanguageRepository
	auth        service.AuthService
	group       service.GroupService
	task        service.TaskService
	contest     service.ContestService
	submissions service.SubmissionService
}

func newGenerator(cfg *config.Config, files filestorage.FileStorageService, opts options) *generator {
	users, tasks, groups, contests := repository.NewUserRepository(), repository.NewTaskRepository(), repository.NewGroupRepository(), repository.NewContestRepository()
	submissions, results, languages := repository.NewSubmissionRepository(), repository.NewSubmissionResultRepository(), repository.NewLanguageRepository()
	fileRepository, testCases := repository.NewFileRepository(), repository.NewTestCaseRepository()

	access := service.NewAccessControlService(repository.NewAccessControlRepository(), users, tasks, contests, groups)
	taskService := service.NewTaskService(files, fileRepository, tasks, testCases, users, groups, submissions, contests, access)
	contestService := service.NewContestService(contests, users, submissions, tasks, groups, access, taskService)
	userService := service.NewUserService(users, contestService)
	// The client is never started, so submissions stay pending. The backend sends pending submissions to the workers.
	client := queue.NewClient(queue.Config{}, utils.NewNamedLogger("queue_client"))
	queueService := service.NewQueueService(tasks, contests, submissions, results, repository.NewQueueMessageRepository(),
		client, cfg.Broker.QueueName, cfg.Broker.ResponseQueueName)

	return &generator{
		options:   opts,
		run:       time.Now().Format("20060102150405"),
		users:     users,
		languages: languages,
		auth:      service.NewAuthService(users, service.NewJWTService(users, cfg.JWTSecretKey, time.Minute)),
		group:     service.NewGroupService(groups, users, userService, access),
		task:      taskService,
		contest:   contestService,
		submissions: service.NewSubmissionService(access, contestService, files, fileRepository, submissions, results, testCases,
			repository.NewTestResultRepository(), groups, tasks, service.NewLanguageService(languages), taskService, userService, queueService),
	}
}

type createdTask struct {
	id      int64
	owner   *schemas.User
	fixture string // archive path without .zip
}

type createdContest struct {
	id           int64
	tasks        []createdTask
	participants []*schemas.User
}

func (g *generator) generate(db database.Database) error {
	if _, err := g.createUsers(db, types.UserRoleAdmin, g.admins); err != nil {
		return err
	}
	teachers, err := g.createUsers(db, types.UserRoleTeacher, g.teachers)
	if err != nil {
		return err
	}
	students, err := g.createUsers(db, types.UserRoleStudent, g.students)
	if err != nil {
		return err
	}
	if err := g.createGroups(db, teachers, students); err != nil {
		return err
	}
	tasks, err := g.createTasks(db, teachers)
	if err != nil {
		return err
	}
	contests, err := g.createContests(db, teachers, students, tasks)
	if err != nil {
		return err
	}
	return g.createSubmissions(db, tasks, contests)
}

func (g *generator) createUsers(db database.Database, role types.UserRole, count int) ([]*schemas.User, error) {
	validate, err := utils.NewValidator()
	if err != nil {
		return nil, err
	}
	users := make([]*schemas.User, 0, count)
	for i := 1; i <= count; i++ {
		request := schemas.UserRegisterRequest{
			Name:            fmt.Sprintf("%s%d", role, i),
			Surname:         "Test" + g.run,
			Email:           fmt.Sprintf("%s%d.%s@test.local", role, i, g.run),
			Password:        g.password,
			ConfirmPassword: g.password,
		}
		if err := validate.Struct(request); err != nil {
			return nil, fmt.Errorf("invalid user, check -password: %w", err)
		}
		if _, err := g.auth.Register(db, request); err != nil {
			return nil, fmt.Errorf("create %s: %w", request.Email, err)
		}
		user, err := g.users.GetByEmail(db, request.Email)
		if err != nil {
			return nil, err
		}
		user.Role = role
		if err := g.users.Edit(db, user); err != nil {
			return nil, err
		}
		users = append(users, service.UserToSchema(user))
	}
	return users, nil
}

func (g *generator) createGroups(db database.Database, teachers, students []*schemas.User) error {
	for i := range g.groups {
		owner := teachers[i%len(teachers)]
		id, err := g.group.Create(db, *owner, &schemas.Group{Name: fmt.Sprintf("Group %d %s", i+1, g.run), CreatedBy: owner.ID})
		if err != nil {
			return fmt.Errorf("create group: %w", err)
		}
		if err := g.group.AddUsers(db, *owner, id, ids(window(students, i*g.groupSize, g.groupSize))); err != nil {
			return fmt.Errorf("add users to group: %w", err)
		}
	}
	return nil
}

func (g *generator) createTasks(db database.Database, teachers []*schemas.User) ([]createdTask, error) {
	archives, err := filepath.Glob(filepath.Join(g.fixtures, "*.zip"))
	if err != nil {
		return nil, err
	}
	if len(archives) == 0 && g.tasks > 0 {
		return nil, fmt.Errorf("no task archives in %s", g.fixtures)
	}
	tasks := make([]createdTask, 0, g.tasks)
	for i := range g.tasks {
		owner, archive := teachers[i%len(teachers)], archives[i%len(archives)]
		fixture := strings.TrimSuffix(archive, ".zip")
		title := fmt.Sprintf("%s %d %s", filepath.Base(fixture), i+1, g.run)
		id, err := g.task.Create(db, owner, &schemas.Task{Title: title, CreatedBy: owner.ID})
		if err != nil {
			return nil, fmt.Errorf("create task: %w", err)
		}
		if err := g.task.ProcessAndUpload(db, owner, id, archive); err != nil {
			return nil, fmt.Errorf("upload %s: %w", archive, err)
		}
		tasks = append(tasks, createdTask{id: id, owner: owner, fixture: fixture})
	}
	return tasks, nil
}

func (g *generator) createContests(db database.Database, teachers, students []*schemas.User, tasks []createdTask) ([]createdContest, error) {
	// A teacher can only add their own tasks to a contest, so contests go to teachers who have tasks.
	if len(tasks) > 0 && len(tasks) < len(teachers) {
		teachers = teachers[:len(tasks)]
	}
	startAt, endAt := time.Now().Add(-time.Hour), time.Now().AddDate(0, 0, 7)
	contests := make([]createdContest, 0, g.contests)
	for i := range g.contests {
		owner := teachers[i%len(teachers)]
		id, err := g.contest.Create(db, owner, &schemas.CreateContest{
			Name: fmt.Sprintf("Contest %d %s", i+1, g.run), Description: "Generated test contest",
			StartAt: startAt, EndAt: schemas.OptionalTime{Set: true, Value: &endAt}, IsSubmissionOpen: true,
		})
		if err != nil {
			return nil, fmt.Errorf("create contest: %w", err)
		}
		contest := createdContest{id: id, participants: window(students, i*g.participants, g.participants)}
		for _, task := range tasks {
			if task.owner != owner || len(contest.tasks) == g.contestTasks {
				continue
			}
			request := &schemas.AddTaskToContest{TaskID: task.id, StartAt: schemas.OptionalTime{Set: true, Value: &startAt}}
			if err := g.contest.AddTaskToContest(db, owner, id, request); err != nil {
				return nil, fmt.Errorf("add task to contest: %w", err)
			}
			contest.tasks = append(contest.tasks, task)
		}
		if len(contest.participants) > 0 {
			if err := g.contest.AddParticipantsToContest(db, owner, id, ids(contest.participants)); err != nil {
				return nil, fmt.Errorf("add participants: %w", err)
			}
		}
		contests = append(contests, contest)
	}
	return contests, nil
}

func (g *generator) createSubmissions(db database.Database, tasks []createdTask, contests []createdContest) error {
	if g.taskSubmissions+g.contestSubmissions == 0 {
		return nil
	}
	languages, err := g.languages.GetEnabled(db)
	if err != nil {
		return err
	}
	for i := range g.taskSubmissions {
		task := tasks[i%len(tasks)]
		if err := g.submit(db, task.owner, task, nil, languages); err != nil {
			return err
		}
	}
	for i := range g.contestSubmissions {
		contest, round := contests[i%len(contests)], i/len(contests)
		user := contest.participants[round%len(contest.participants)]
		// Move to the next task once every participant has submitted the current one.
		task := contest.tasks[round/len(contest.participants)%len(contest.tasks)]
		if err := g.submit(db, user, task, &contest.id, languages); err != nil {
			return err
		}
	}
	return nil
}

func (g *generator) submit(db database.Database, user *schemas.User, task createdTask, contestID *int64, languages []models.LanguageConfig) error {
	for _, language := range languages {
		solution := task.fixture + "." + strings.TrimPrefix(language.FileExtension, ".")
		if _, err := os.Stat(solution); err != nil {
			continue
		}
		if _, err := g.submissions.Submit(db, user, task.id, language.ID, contestID, solution); err != nil {
			return fmt.Errorf("submit %s: %w", solution, err)
		}
		return nil
	}
	return fmt.Errorf("no solution of %s for an enabled language. Languages appear after the backend first connects to a worker", task.fixture)
}

// window returns up to size users starting at start, wrapping around, without repeating anyone.
func window(users []*schemas.User, start, size int) []*schemas.User {
	result := make([]*schemas.User, 0, size)
	for i := range min(size, len(users)) {
		result = append(result, users[(start+i)%len(users)])
	}
	return result
}

func ids(users []*schemas.User) []int64 {
	result := make([]int64, len(users))
	for i, user := range users {
		result[i] = user.ID
	}
	return result
}
