//go:build integration

package repository_test

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/mini-maxit/backend/internal/config"
	"github.com/mini-maxit/backend/internal/database"
	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// testDB connects to an empty, migrated database on localhost:TEST_DB_PORT (user postgres, password and name "audit").
// The tables it uses are emptied first.
func testDB(t *testing.T) *database.PostgresDB {
	t.Helper()
	port, err := strconv.ParseUint(os.Getenv("TEST_DB_PORT"), 10, 16)
	if err != nil {
		t.Skip("TEST_DB_PORT is not set")
	}
	db, err := database.NewPostgresDB(&config.Config{DB: config.DBConfig{
		Host: "127.0.0.1", Port: uint16(port), User: "postgres", Password: "audit", Name: "audit",
	}})
	require.NoError(t, err)
	exec(t, db, `TRUNCATE maxit.users, maxit.contests, maxit.tasks, maxit.files, maxit.language_configs CASCADE`)
	exec(t, db, `INSERT INTO maxit.users(id,name,surname,email,password_hash,role) VALUES (7,'A','A','a@x','x','student'),(8,'B','B','b@x','x','student')`)
	exec(t, db, `INSERT INTO maxit.contests(id,name,created_by,start_at) VALUES (3,'c',7,now()),(4,'d',7,now())`)
	exec(t, db, `INSERT INTO maxit.contest_participants(contest_id,user_id) VALUES (3,7),(3,8),(4,7)`)
	exec(t, db, `INSERT INTO maxit.files(id,filename,path,bucket,server_type) VALUES (1,'f','p','b','s')`)
	exec(t, db, `INSERT INTO maxit.tasks(id,title,description_file_id,created_by) VALUES (5,'t',1,7)`)
	exec(t, db, `INSERT INTO maxit.contest_tasks(contest_id,task_id,start_at) VALUES (3,5,now()),(4,5,now())`)
	exec(t, db, `INSERT INTO maxit.language_configs(id,type,version,file_extension) VALUES (1,'CPP','17','.cpp')`)
	return db
}

func exec(t *testing.T, db database.Database, query string, args ...any) {
	t.Helper()
	require.NoError(t, db.GetInstance().Exec(query, args...).Error)
}

func addTestCases(t *testing.T, db database.Database, count int) []models.TestCase {
	t.Helper()
	repo := repository.NewTestCaseRepository()
	for i := 1; i <= count; i++ {
		require.NoError(t, repo.Create(db, &models.TestCase{TaskID: 5, InputFileID: 1, OutputFileID: 1, Order: i, TimeLimitMs: 1000, MemoryLimitKB: 1}))
	}
	testCases, err := repo.GetByTask(db, 5)
	require.NoError(t, err)
	return testCases
}

// addSubmission stores a submission of user 7 in the contest with a result for every test case.
func addSubmission(t *testing.T, db database.Database, contestID int64, order int, testCases []models.TestCase, passed bool) (int64, int64) {
	t.Helper()
	id, err := repository.NewSubmissionRepository().Create(db, &models.Submission{
		TaskID: 5, UserID: 7, Order: order, LanguageID: 1, FileID: 1, ContestID: &contestID, Status: types.SubmissionStatusReceived,
	})
	require.NoError(t, err)
	resultID, err := repository.NewSubmissionResultRepository().Create(db, models.SubmissionResult{SubmissionID: id, Code: types.SubmissionResultCodeSuccess})
	require.NoError(t, err)
	for _, testCase := range testCases {
		require.NoError(t, repository.NewTestResultRepository().Create(db, &models.TestResult{
			SubmissionResultID: resultID, TestCaseID: testCase.ID, Passed: &passed, StatusCode: types.TestResultStatusCodeOK,
			StdoutFileID: 1, StderrFileID: 1, DiffFileID: 1,
		}))
	}
	return id, resultID
}

func TestReplacedTestCases(t *testing.T) {
	db := testDB(t)
	testCases, results := repository.NewTestCaseRepository(), repository.NewSubmissionResultRepository()
	old := addTestCases(t, db, 3)
	submissionID, resultID := addSubmission(t, db, 3, 1, old, true)

	require.NoError(t, repository.NewSubmissionRepository().MarkEvaluated(db, submissionID))

	require.NoError(t, testCases.DeleteAll(db, 5))
	current := addTestCases(t, db, 2)
	require.Len(t, current, 2, "only the new upload counts")
	id, err := testCases.GetTestCaseID(db, 5, 1)
	require.NoError(t, err)
	assert.Equal(t, current[0].ID, id)

	contests, err := repository.NewContestRepository().GetContestsForUserWithStats(db, 7)
	require.NoError(t, err)
	for _, contest := range contests {
		assert.EqualValues(t, 2, contest.TestCount)
		if contest.ID == 3 {
			assert.EqualValues(t, 2, contest.SolvedTestCount, "3 old tests passed, but only 2 exist now")
		}
	}

	// The older submission still belongs to the old test cases, in order, also after rows were rewritten.
	first, err := repository.NewTestResultRepository().GetBySubmissionAndOrder(db, submissionID, 1)
	require.NoError(t, err)
	assert.Equal(t, old[0].ID, first.TestCaseID)
	require.NoError(t, repository.NewTestResultRepository().Put(db, first))
	result, err := results.Get(db, resultID)
	require.NoError(t, err)
	require.Len(t, result.TestResults, 3)
	for i, testResult := range result.TestResults {
		assert.Equal(t, i+1, testResult.TestCase.Order)
		assert.Equal(t, "p", testResult.TestCase.InputFile.Path)
	}

	// Saving a result with loaded test cases must not bring the old ones back.
	result, err = results.GetBySubmission(db, submissionID)
	require.NoError(t, err)
	result.Message = strings.Repeat("x", 5000)
	require.NoError(t, results.Put(db, result))
	current, err = testCases.GetByTask(db, 5)
	require.NoError(t, err)
	assert.Len(t, current, 2)
}

func TestContestStatsAreSeparate(t *testing.T) {
	db := testDB(t)
	repo := repository.NewSubmissionRepository()
	id, _ := addSubmission(t, db, 3, 1, addTestCases(t, db, 2), true)
	require.NoError(t, repo.MarkEvaluated(db, id))

	for contestID, want := range map[int64]struct {
		score    float64
		attempts int
	}{3: {100, 1}, 4: {0, 0}} {
		score, err := repo.GetBestScoreForTaskByUser(db, contestID, 5, 7)
		require.NoError(t, err)
		assert.InDelta(t, want.score, score, 0.01)
		attempts, err := repo.GetAttemptCountForTaskByUser(db, contestID, 5, 7)
		require.NoError(t, err)
		assert.Equal(t, want.attempts, attempts)
	}
	contests, err := repository.NewContestRepository().GetContestsForUserWithStats(db, 7)
	require.NoError(t, err)
	require.Len(t, contests, 2)
	for _, contest := range contests {
		if contest.ID == 3 {
			assert.EqualValues(t, 1, contest.SolvedTaskCount)
			assert.EqualValues(t, 2, contest.SolvedTestCount)
		} else {
			assert.Zero(t, contest.SolvedTaskCount)
			assert.Zero(t, contest.SolvedTestCount)
		}
	}

	for _, userID := range []int64{7, 8} {
		stats, err := repo.GetUserStatsForContest(db, 3, &userID)
		require.NoError(t, err)
		require.Len(t, stats, 1)
		assert.Equal(t, userID, stats[0].User.ID)
		assert.Len(t, stats[0].TaskBreakdown, 1)
	}
}

func TestSubmissionStatus(t *testing.T) {
	db := testDB(t)
	repo := repository.NewSubmissionRepository()
	id, _ := addSubmission(t, db, 3, 1, nil, true)

	require.NoError(t, repo.MarkFailed(db, id, strings.Repeat("e", 1000)))
	require.NoError(t, repo.MarkProcessing(db, id))
	submission, err := repo.Get(db, id)
	require.NoError(t, err)
	assert.Equal(t, types.SubmissionStatusEvaluated, submission.Status, "a late MarkProcessing must not undo the result")
	assert.Equal(t, types.SubmissionResultCodeInternlError, submission.Result.Code)
}

func TestConcurrentSubmitsGetDistinctOrders(t *testing.T) {
	db := testDB(t)
	repo := repository.NewSubmissionRepository()
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			assert.NoError(t, db.NewSession().Transaction(func(tx database.Database) error {
				latest, err := repo.GetLatestForTaskByUser(tx, 5, 7)
				if err != nil {
					return err
				}
				order := 1
				if latest != nil {
					order = latest.Order + 1
				}
				_, err = repo.Create(tx, &models.Submission{TaskID: 5, UserID: 7, Order: order, LanguageID: 1, FileID: 1, Status: types.SubmissionStatusReceived})
				return err
			}))
		})
	}
	wg.Wait()
	latest, err := repo.GetLatestForTaskByUser(db, 5, 7)
	require.NoError(t, err)
	assert.Equal(t, 10, latest.Order)
}

func TestTransactionRollsBack(t *testing.T) {
	db := testDB(t)
	repo := repository.NewTestCaseRepository()
	create := func(tx database.Database) error {
		return repo.Create(tx, &models.TestCase{TaskID: 5, InputFileID: 1, OutputFileID: 1, Order: 1})
	}
	for range 20 {
		require.Error(t, db.Transaction(func(tx database.Database) error { return errors.Join(create(tx), errors.New("stop")) }))
		assert.Panics(t, func() { _ = db.Transaction(func(tx database.Database) error { _ = create(tx); panic("boom") }) })
	}
	testCases, err := repo.GetByTask(db, 5)
	require.NoError(t, err)
	assert.Empty(t, testCases)
	sqlDB, err := db.DB().DB()
	require.NoError(t, err)
	assert.Zero(t, sqlDB.Stats().InUse, "no connection may stay in an open transaction")
}

func TestTaskLanguages(t *testing.T) {
	db := testDB(t)
	exec(t, db, `INSERT INTO maxit.language_configs(id,type,version,file_extension) VALUES (2,'PYTHON','3','.py')`)
	repo := repository.NewTaskRepository()
	languageIDs := func() []int64 {
		task, err := repo.Get(db, 5)
		require.NoError(t, err)
		ids := []int64{}
		for _, language := range task.Languages {
			ids = append(ids, language.ID)
		}
		return ids
	}
	assert.Empty(t, languageIDs())
	require.NoError(t, repo.SetLanguages(db, 5, []int64{1, 2, 2}))
	assert.ElementsMatch(t, []int64{1, 2}, languageIDs())
	require.NoError(t, repo.SetLanguages(db, 5, []int64{2}))
	assert.Equal(t, []int64{2}, languageIDs())
	require.ErrorIs(t, repo.SetLanguages(db, 5, []int64{1, 99}), gorm.ErrRecordNotFound)
	assert.Equal(t, []int64{2}, languageIDs(), "a failed change keeps the old languages")
	require.NoError(t, repo.SetLanguages(db, 5, []int64{}))
	assert.Empty(t, languageIDs())
}
