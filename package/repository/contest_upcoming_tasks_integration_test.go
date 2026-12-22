//go:build integration

package repository_test

import (
	"testing"

	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/repository"
	"github.com/mini-maxit/backend/package/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpcomingContestTasksVisibility(t *testing.T) {
	db := testDB(t)
	exec(t, db, `INSERT INTO maxit.users(id,name,surname,email,password_hash,role) VALUES (9,'T','T','t@x','x','teacher'),(10,'R','R','r@x','x','admin')`)
	exec(t, db, `INSERT INTO maxit.access_controls(resource_type,resource_id,user_id,permission) VALUES ('contest',3,9,'edit')`)
	exec(t, db, `INSERT INTO maxit.tasks(id,title,description_file_id,created_by) VALUES (6,'upcoming',1,9)`)
	exec(t, db, `INSERT INTO maxit.contest_tasks(contest_id,task_id,start_at,position) VALUES (3,6,now() + interval '1 day',1)`)

	contests, users, tasks, groups := repository.NewContestRepository(), repository.NewUserRepository(), repository.NewTaskRepository(), repository.NewGroupRepository()
	access := service.NewAccessControlService(repository.NewAccessControlRepository(), users, tasks, contests, groups)
	cs := service.NewContestService(contests, users, repository.NewSubmissionRepository(), tasks, groups, access, nil)

	for _, tc := range []struct {
		name   string
		user   schemas.User
		titles []string
	}{
		{"participant", schemas.User{ID: 7, Role: types.UserRoleStudent}, []string{"t"}},
		{"collaborator", schemas.User{ID: 9, Role: types.UserRoleTeacher}, []string{"t", "upcoming"}},
		{"admin", schemas.User{ID: 10, Role: types.UserRoleAdmin}, []string{"t", "upcoming"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			progress, err := cs.GetTaskProgressForContest(db, &tc.user, 3)
			require.NoError(t, err)
			var titles []string
			for _, task := range progress {
				titles = append(titles, task.Title)
			}
			assert.Equal(t, tc.titles, titles, "task progress")

			results, err := cs.GetMyContestResults(db, &tc.user, 3)
			require.NoError(t, err)
			titles = nil
			for _, result := range results.TaskResults {
				titles = append(titles, result.Task.Title)
			}
			assert.Equal(t, tc.titles, titles, "results")

			page, err := cs.GetTasksForContest(db, &tc.user, 3, schemas.PaginationParams{Limit: 10}, "")
			require.NoError(t, err)
			titles = nil
			for _, task := range page.Items {
				titles = append(titles, task.Task.Title)
			}
			assert.Equal(t, tc.titles, titles, "management list")
			assert.Equal(t, len(tc.titles), page.Pagination.TotalItems, "hidden tasks are not counted")
		})
	}
}
