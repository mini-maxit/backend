package service_test

import (
	stderrors "errors"
	"testing"
	"time"

	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	"github.com/mini-maxit/backend/package/repository"
	mock_repository "github.com/mini-maxit/backend/package/repository/mocks"
	"github.com/mini-maxit/backend/package/service"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"
)

type contestFixture struct {
	cs  service.ContestService
	cr  *mock_repository.MockContestRepository
	ur  *mock_repository.MockUserRepository
	sr  *mock_repository.MockSubmissionRepository
	tr  *mock_repository.MockTaskRepository
	ts  *mock_service.MockTaskService
	acs *mock_service.MockAccessControlService
	db  *testutils.MockDatabase
}

func newContestFixture(t *testing.T) *contestFixture {
	ctrl := gomock.NewController(t)
	f := &contestFixture{
		cr:  mock_repository.NewMockContestRepository(ctrl),
		ur:  mock_repository.NewMockUserRepository(ctrl),
		sr:  mock_repository.NewMockSubmissionRepository(ctrl),
		tr:  mock_repository.NewMockTaskRepository(ctrl),
		ts:  mock_service.NewMockTaskService(ctrl),
		acs: mock_service.NewMockAccessControlService(ctrl),
		db:  &testutils.MockDatabase{},
	}
	f.cs = service.NewContestService(f.cr, f.ur, f.sr, f.tr, mock_repository.NewMockGroupRepository(ctrl), f.acs, f.ts)
	return f
}

// expectPermission sets up hasContestPermission: contest lookup then the access-control decision.
func (f *contestFixture) expectPermission(contest *models.Contest, user *schemas.User, perm types.Permission, result error) {
	f.cr.EXPECT().Get(f.db, contest.ID).Return(contest, nil)
	f.acs.EXPECT().CanUserAccess(f.db, types.ResourceTypeContest, contest.ID, user, perm).Return(result)
}

var (
	teacher = &schemas.User{ID: 2, Role: types.UserRoleTeacher}
	student = &schemas.User{ID: 3, Role: types.UserRoleStudent}
)

func ptrTime(t time.Time) *time.Time { return &t }
func ptrInt64(v int64) *int64        { return &v }

func TestContestService_Create(t *testing.T) {
	valid := func() *schemas.CreateContest {
		return &schemas.CreateContest{Name: "Spring Cup", Description: "d", StartAt: time.Now()}
	}

	t.Run("students cannot create", func(t *testing.T) {
		f := newContestFixture(t)
		_, err := f.cs.Create(f.db, student, valid())
		require.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("validation error", func(t *testing.T) {
		f := newContestFixture(t)
		c := valid()
		c.Name = "ab"
		_, err := f.cs.Create(f.db, teacher, c)
		require.Error(t, err)
	})

	t.Run("creates contest and grants owner", func(t *testing.T) {
		f := newContestFixture(t)
		c := valid()
		end := c.StartAt.Add(time.Hour)
		c.EndAt = schemas.OptionalTime{Set: true, Value: &end}
		c.IsPublic = true

		f.cr.EXPECT().Create(f.db, gomock.Any()).DoAndReturn(func(_ any, m *models.Contest) (int64, error) {
			assert.Equal(t, "Spring Cup", m.Name)
			assert.Equal(t, teacher.ID, m.CreatedBy)
			assert.True(t, m.IsPublic)
			assert.Equal(t, &end, m.EndAt)
			return 42, nil
		})
		f.acs.EXPECT().GrantOwnerAccess(f.db, types.ResourceTypeContest, int64(42), teacher.ID).Return(nil)

		id, err := f.cs.Create(f.db, teacher, c)
		require.NoError(t, err)
		assert.Equal(t, int64(42), id)
	})

	t.Run("repository and grant errors propagate", func(t *testing.T) {
		f := newContestFixture(t)
		dbErr := stderrors.New("db")
		f.cr.EXPECT().Create(f.db, gomock.Any()).Return(int64(0), dbErr)
		_, err := f.cs.Create(f.db, teacher, valid())
		require.ErrorIs(t, err, dbErr)

		f.cr.EXPECT().Create(f.db, gomock.Any()).Return(int64(1), nil)
		f.acs.EXPECT().GrantOwnerAccess(f.db, types.ResourceTypeContest, int64(1), teacher.ID).Return(dbErr)
		_, err = f.cs.Create(f.db, teacher, valid())
		require.ErrorIs(t, err, dbErr)
	})

	t.Run("end before start is rejected", func(t *testing.T) {
		f := newContestFixture(t)
		c := valid()
		c.EndAt = schemas.OptionalTime{Set: true, Value: ptrTime(c.StartAt.Add(-time.Hour))}
		_, err := f.cs.Create(f.db, teacher, c)
		require.ErrorIs(t, err, errors.ErrEndBeforeStart)
	})
}

func TestContestService_Delete(t *testing.T) {
	contest := &models.Contest{ID: 5}

	t.Run("requires owner", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionOwner, errors.ErrForbidden)
		require.ErrorIs(t, f.cs.Delete(f.db, teacher, 5), errors.ErrForbidden)
	})

	t.Run("missing contest is not found", func(t *testing.T) {
		f := newContestFixture(t)
		f.cr.EXPECT().Get(f.db, int64(5)).Return(nil, gorm.ErrRecordNotFound)
		require.ErrorIs(t, f.cs.Delete(f.db, teacher, 5), errors.ErrNotFound)
	})

	t.Run("owner deletes", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionOwner, nil)
		f.cr.EXPECT().Delete(f.db, int64(5)).Return(nil)
		require.NoError(t, f.cs.Delete(f.db, teacher, 5))
	})
}

func TestContestService_ValidateContestSubmission(t *testing.T) {
	past := time.Now().Add(-time.Hour)
	future := time.Now().Add(time.Hour)
	openContest := func() *models.Contest {
		return &models.Contest{ID: 1, IsSubmissionOpen: true, StartAt: past}
	}
	openTask := func() *models.ContestTask {
		return &models.ContestTask{ContestID: 1, TaskID: 9, IsSubmissionOpen: true, StartAt: past}
	}

	tests := []struct {
		name        string
		contest     *models.Contest
		contestErr  error
		participant *bool
		task        *models.ContestTask
		taskErr     error
		want        error
	}{
		{name: "contest missing", contestErr: gorm.ErrRecordNotFound, want: errors.ErrNotFound},
		{name: "contest closed", contest: &models.Contest{ID: 1, StartAt: past}, want: errors.ErrContestSubmissionClosed},
		{name: "contest not started", contest: &models.Contest{ID: 1, IsSubmissionOpen: true, StartAt: future}, want: errors.ErrContestNotStarted},
		{name: "contest ended", contest: &models.Contest{ID: 1, IsSubmissionOpen: true, StartAt: past, EndAt: ptrTime(past)}, want: errors.ErrContestEnded},
		{name: "not participant", contest: openContest(), participant: new(bool), want: errors.ErrNotContestParticipant},
		{name: "task not in contest", contest: openContest(), participant: ptrBool(true), taskErr: gorm.ErrRecordNotFound, want: errors.ErrTaskNotInContest},
		{name: "task closed", contest: openContest(), participant: ptrBool(true), task: &models.ContestTask{StartAt: past}, want: errors.ErrTaskSubmissionClosed},
		{name: "task not started", contest: openContest(), participant: ptrBool(true), task: &models.ContestTask{IsSubmissionOpen: true, StartAt: future}, want: errors.ErrTaskNotStarted},
		{name: "task ended", contest: openContest(), participant: ptrBool(true), task: &models.ContestTask{IsSubmissionOpen: true, StartAt: past, EndAt: ptrTime(past)}, want: errors.ErrTaskSubmissionEnded},
		{name: "all open", contest: openContest(), participant: ptrBool(true), task: openTask(), want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newContestFixture(t)
			f.cr.EXPECT().Get(f.db, int64(1)).Return(tt.contest, tt.contestErr)
			if tt.participant != nil {
				f.cr.EXPECT().IsUserParticipant(f.db, int64(1), int64(3)).Return(*tt.participant, nil)
				if *tt.participant {
					f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(tt.task, tt.taskErr)
				}
			}
			err := f.cs.ValidateContestSubmission(f.db, 1, 9, 3)
			if tt.want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tt.want)
			}
		})
	}
}

func ptrBool(b bool) *bool { return &b }

func TestContestService_AddTaskToContest(t *testing.T) {
	contestEnd := time.Now().Add(24 * time.Hour)
	contest := &models.Contest{ID: 1, EndAt: &contestEnd}

	t.Run("invalid limit", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		err := f.cs.AddTaskToContest(f.db, teacher, 1, &schemas.AddTaskToContest{TaskID: 9, TimeLimitMs: schemas.OptionalInt64{Set: true, Value: ptrInt64(0)}})
		require.ErrorIs(t, err, errors.ErrInvalidData)
	})

	t.Run("task not found", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil)
		f.tr.EXPECT().Get(f.db, int64(9)).Return(nil, gorm.ErrRecordNotFound)
		err := f.cs.AddTaskToContest(f.db, teacher, 1, &schemas.AddTaskToContest{TaskID: 9})
		require.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("must collaborate on the task", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil)
		f.tr.EXPECT().Get(f.db, int64(9)).Return(&models.Task{ID: 9}, nil)
		f.acs.EXPECT().CanUserAccess(f.db, types.ResourceTypeTask, int64(9), teacher, types.PermissionEdit).Return(errors.ErrForbidden)
		err := f.cs.AddTaskToContest(f.db, teacher, 1, &schemas.AddTaskToContest{TaskID: 9})
		require.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("start after contest end", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil)
		f.tr.EXPECT().Get(f.db, int64(9)).Return(&models.Task{ID: 9}, nil)
		f.acs.EXPECT().CanUserAccess(f.db, types.ResourceTypeTask, int64(9), teacher, types.PermissionEdit).Return(nil)
		start := contestEnd.Add(time.Hour)
		err := f.cs.AddTaskToContest(f.db, teacher, 1, &schemas.AddTaskToContest{TaskID: 9, StartAt: schemas.OptionalTime{Set: true, Value: &start}})
		require.ErrorIs(t, err, errors.ErrEndBeforeStart)
	})

	t.Run("adds with contest end and limits", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil)
		f.tr.EXPECT().Get(f.db, int64(9)).Return(&models.Task{ID: 9}, nil)
		f.acs.EXPECT().CanUserAccess(f.db, types.ResourceTypeTask, int64(9), teacher, types.PermissionEdit).Return(nil)
		f.cr.EXPECT().AddTaskToContest(f.db, gomock.Any()).DoAndReturn(func(_ any, ct models.ContestTask) error {
			assert.Equal(t, int64(9), ct.TaskID)
			assert.Equal(t, &contestEnd, ct.EndAt, "task inherits contest end")
			assert.True(t, ct.IsSubmissionOpen)
			assert.Equal(t, int64(500), *ct.TimeLimitMs)
			assert.Nil(t, ct.MemoryLimitKB)
			return nil
		})
		err := f.cs.AddTaskToContest(f.db, teacher, 1, &schemas.AddTaskToContest{TaskID: 9, TimeLimitMs: schemas.OptionalInt64{Set: true, Value: ptrInt64(500)}})
		require.NoError(t, err)
	})
}

func TestContestService_UpdateTaskInContest(t *testing.T) {
	contest := &models.Contest{ID: 1}
	storedStart := time.Now().Add(-24 * time.Hour).Truncate(time.Second)
	storedEnd := storedStart.Add(48 * time.Hour)
	stored := &models.ContestTask{ContestID: 1, TaskID: 9, StartAt: storedStart, EndAt: &storedEnd}

	t.Run("task not in contest", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(nil, gorm.ErrRecordNotFound)
		err := f.cs.UpdateTaskInContest(f.db, teacher, 1, 9, &schemas.UpdateTaskInContest{})
		require.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("negative memory limit", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		err := f.cs.UpdateTaskInContest(f.db, teacher, 1, 9, &schemas.UpdateTaskInContest{MemoryLimitKB: schemas.OptionalInt64{Set: true, Value: ptrInt64(-1)}})
		require.ErrorIs(t, err, errors.ErrInvalidData)
	})

	t.Run("end before start", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(stored, nil)
		start := time.Now()
		end := start.Add(-time.Hour)
		err := f.cs.UpdateTaskInContest(f.db, teacher, 1, 9, &schemas.UpdateTaskInContest{
			StartAt: schemas.OptionalTime{Set: true, Value: &start},
			EndAt:   schemas.OptionalTime{Set: true, Value: &end},
		})
		require.ErrorIs(t, err, errors.ErrEndBeforeStart)
	})

	t.Run("updates timing without limits", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(stored, nil)
		f.cr.EXPECT().UpdateTaskInContest(f.db, gomock.Any()).Return(nil)
		require.NoError(t, f.cs.UpdateTaskInContest(f.db, teacher, 1, 9, &schemas.UpdateTaskInContest{}))
	})

	t.Run("omitted dates keep stored values", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(stored, nil)
		f.cr.EXPECT().UpdateTaskInContest(f.db, gomock.Any()).DoAndReturn(func(_ any, ct models.ContestTask) error {
			assert.Equal(t, storedStart, ct.StartAt)
			require.NotNil(t, ct.EndAt)
			assert.Equal(t, storedEnd, *ct.EndAt)
			return nil
		})
		f.cr.EXPECT().UpdateContestTaskLimits(f.db, int64(1), int64(9), gomock.Any()).Return(nil)
		require.NoError(t, f.cs.UpdateTaskInContest(f.db, teacher, 1, 9, &schemas.UpdateTaskInContest{
			TimeLimitMs: schemas.OptionalInt64{Set: true, Value: ptrInt64(1000)},
		}))
	})

	t.Run("explicit null end clears it", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(stored, nil)
		f.cr.EXPECT().UpdateTaskInContest(f.db, gomock.Any()).DoAndReturn(func(_ any, ct models.ContestTask) error {
			assert.Nil(t, ct.EndAt)
			return nil
		})
		require.NoError(t, f.cs.UpdateTaskInContest(f.db, teacher, 1, 9, &schemas.UpdateTaskInContest{EndAt: schemas.OptionalTime{Set: true}}))
	})

	t.Run("lookup error", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		boom := stderrors.New("db")
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(nil, boom)
		require.ErrorIs(t, f.cs.UpdateTaskInContest(f.db, teacher, 1, 9, &schemas.UpdateTaskInContest{}), boom)
	})

	t.Run("null clears a limit, number sets it", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(stored, nil)
		f.cr.EXPECT().UpdateTaskInContest(f.db, gomock.Any()).Return(nil)
		f.cr.EXPECT().UpdateContestTaskLimits(f.db, int64(1), int64(9), gomock.Any()).DoAndReturn(
			func(_ any, _, _ int64, limits map[string]any) error {
				assert.Nil(t, limits["time_limit_ms"])
				assert.Contains(t, limits, "time_limit_ms")
				assert.Equal(t, ptrInt64(2048), limits["memory_limit_kb"])
				return nil
			})
		err := f.cs.UpdateTaskInContest(f.db, teacher, 1, 9, &schemas.UpdateTaskInContest{
			TimeLimitMs:   schemas.OptionalInt64{Set: true},
			MemoryLimitKB: schemas.OptionalInt64{Set: true, Value: ptrInt64(2048)},
		})
		require.NoError(t, err)
	})
}

func TestContestService_GetUserContests(t *testing.T) {
	now := time.Now()

	t.Run("user not found", func(t *testing.T) {
		f := newContestFixture(t)
		f.ur.EXPECT().Get(f.db, int64(3)).Return(nil, gorm.ErrRecordNotFound)
		_, err := f.cs.GetUserContests(f.db, 3)
		require.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("buckets contests by time", func(t *testing.T) {
		f := newContestFixture(t)
		f.ur.EXPECT().Get(f.db, int64(3)).Return(&models.User{ID: 3}, nil)
		f.cr.EXPECT().GetContestsForUserWithStats(f.db, int64(3)).Return([]models.ParticipantContestStats{
			{Contest: models.Contest{ID: 1, StartAt: now.Add(time.Hour)}},
			{Contest: models.Contest{ID: 2, StartAt: now.Add(-time.Hour)}},
			{Contest: models.Contest{ID: 3, StartAt: now.Add(-2 * time.Hour), EndAt: ptrTime(now.Add(-time.Hour))},
				TaskCount: 4, SolvedTaskCount: 1, TestCount: 10, SolvedTestCount: 7},
		}, nil)

		res, err := f.cs.GetUserContests(f.db, 3)
		require.NoError(t, err)
		require.Len(t, res.Upcoming, 1)
		require.Len(t, res.Ongoing, 1)
		require.Len(t, res.Past, 1)
		assert.Equal(t, int64(1), res.Upcoming[0].ID)
		assert.Equal(t, types.ContestStatusOngoing, res.Ongoing[0].Status)
		assert.InDelta(t, 25.0, res.Past[0].SolvedTaskPercentage, 0.001)
		assert.Equal(t, int64(7), res.Past[0].Score)
		assert.Equal(t, int64(10), res.Past[0].MaximumScore)
	})

	t.Run("past contest with no tasks has 0%", func(t *testing.T) {
		out := service.ParticipantContestStatsToPastSchema(&models.ParticipantContestStats{
			Contest: models.Contest{StartAt: now.Add(-2 * time.Hour), EndAt: ptrTime(now.Add(-time.Hour))},
		})
		assert.Zero(t, out.SolvedTaskPercentage)
		assert.Equal(t, types.ContestStatusPast, out.Status)
	})
}

func TestContestService_GetContestTask(t *testing.T) {
	contest := &models.Contest{ID: 1}

	t.Run("task not started is hidden", func(t *testing.T) {
		f := newContestFixture(t)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil)
		expectContestAccess(f.cr, f.acs, f.db, 1, student, true)
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(&models.ContestTask{StartAt: time.Now().Add(time.Hour)}, nil)
		_, err := f.cs.GetContestTask(f.db, student, 1, 9)
		require.ErrorIs(t, err, errors.ErrTaskNotStarted)
	})

	t.Run("non-participant forbidden", func(t *testing.T) {
		f := newContestFixture(t)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil)
		expectContestAccess(f.cr, f.acs, f.db, 1, student, false)
		_, err := f.cs.GetContestTask(f.db, student, 1, 9)
		require.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("task not in contest", func(t *testing.T) {
		f := newContestFixture(t)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil)
		expectContestAccess(f.cr, f.acs, f.db, 1, student, true)
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(nil, gorm.ErrRecordNotFound)
		_, err := f.cs.GetContestTask(f.db, student, 1, 9)
		require.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("started task is returned", func(t *testing.T) {
		f := newContestFixture(t)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil)
		expectContestAccess(f.cr, f.acs, f.db, 1, student, true)
		f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(&models.ContestTask{StartAt: time.Now().Add(-time.Hour)}, nil)
		f.ts.EXPECT().Get(f.db, student, int64(9)).Return(&schemas.TaskDetailed{ID: 9}, nil)
		task, err := f.cs.GetContestTask(f.db, student, 1, 9)
		require.NoError(t, err)
		assert.Equal(t, int64(9), task.ID)
	})
}

func TestContestService_GetTaskProgressForContest(t *testing.T) {
	f := newContestFixture(t)
	contest := &models.Contest{ID: 1}
	f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil)
	expectContestAccess(f.cr, f.acs, f.db, 1, student, true)
	f.cr.EXPECT().GetTasksForContest(f.db, int64(1), true).Return([]models.Task{{ID: 9, Title: "A"}, {ID: 10, Title: "B"}}, nil)
	f.sr.EXPECT().GetBestScoreForTaskByUser(f.db, int64(1), int64(9), student.ID).Return(80.0, nil)
	f.sr.EXPECT().GetAttemptCountForTaskByUser(f.db, int64(1), int64(9), student.ID).Return(3, nil)
	f.sr.EXPECT().GetBestScoreForTaskByUser(f.db, int64(1), int64(10), student.ID).Return(0.0, stderrors.New("db"))
	f.sr.EXPECT().GetAttemptCountForTaskByUser(f.db, int64(1), int64(10), student.ID).Return(0, nil)

	res, err := f.cs.GetTaskProgressForContest(f.db, student, 1)
	require.NoError(t, err, "stat lookup errors are logged, not returned")
	require.Len(t, res, 2)
	assert.InDelta(t, 80.0, res[0].AttemptsSummary.BestScore, 0.001)
	assert.Equal(t, 3, res[0].AttemptsSummary.AttemptCount)
}

func TestContestService_GetTasksForContest(t *testing.T) {
	t.Run("default sort is by position", func(t *testing.T) {
		f := newContestFixture(t)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(&models.Contest{ID: 1}, nil)
		expectContestAccess(f.cr, f.acs, f.db, 1, student, true)
		f.cr.EXPECT().GetContestTasksWithSettings(f.db, int64(1), true, gomock.Any(), "q").DoAndReturn(
			func(_ any, _ int64, _ bool, p schemas.PaginationParams, _ string) ([]models.ContestTask, int64, error) {
				assert.Equal(t, "position:asc", p.Sort)
				return []models.ContestTask{{TaskID: 9, Position: 1, Task: models.Task{ID: 9, Title: "A"}}}, 1, nil
			})
		res, err := f.cs.GetTasksForContest(f.db, student, 1, schemas.PaginationParams{Limit: 10}, "q")
		require.NoError(t, err)
		require.Len(t, res.Items, 1)
		assert.Equal(t, int64(1), res.Items[0].Position)
	})

	t.Run("missing contest", func(t *testing.T) {
		f := newContestFixture(t)
		f.cr.EXPECT().Get(f.db, int64(1)).Return(nil, gorm.ErrRecordNotFound)
		_, err := f.cs.GetTasksForContest(f.db, student, 1, schemas.PaginationParams{Limit: 10}, "")
		require.ErrorIs(t, err, errors.ErrNotFound)
	})
}

func TestContestService_CollaboratorsAndAdminsGetUpcomingTasks(t *testing.T) {
	contest := &models.Contest{ID: 1}
	for _, user := range []*schemas.User{teacher, {ID: 1, Role: types.UserRoleAdmin}} {
		t.Run(string(user.Role), func(t *testing.T) {
			f := newContestFixture(t)
			f.cr.EXPECT().Get(f.db, int64(1)).Return(contest, nil).AnyTimes()
			f.acs.EXPECT().CanUserAccess(f.db, types.ResourceTypeContest, int64(1), user, types.PermissionEdit).Return(nil).Times(3)
			f.cr.EXPECT().GetTasksForContest(f.db, int64(1), false).Return(nil, nil).Times(2)
			f.cr.EXPECT().GetContestTasksWithSettings(f.db, int64(1), false, gomock.Any(), "").Return(nil, int64(0), nil)
			f.sr.EXPECT().GetAllTaskStatsForContestUser(f.db, int64(1), user.ID).Return(nil, nil)

			_, err := f.cs.GetTaskProgressForContest(f.db, user, 1)
			require.NoError(t, err)
			_, err = f.cs.GetMyContestResults(f.db, user, 1)
			require.NoError(t, err)
			_, err = f.cs.GetTasksForContest(f.db, user, 1, schemas.PaginationParams{Limit: 10}, "")
			require.NoError(t, err)
		})
	}
}

func TestContestService_Participants(t *testing.T) {
	contest := &models.Contest{ID: 1}

	t.Run("assignable participants default sort and mapping", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().GetAssignableParticipants(f.db, int64(1), gomock.Any()).DoAndReturn(
			func(_ any, _ int64, p schemas.PaginationParams) ([]models.User, int64, error) {
				assert.Equal(t, "name:asc", p.Sort)
				return []models.User{{ID: 7, Name: "Ann", Role: types.UserRoleStudent}}, 1, nil
			})
		res, err := f.cs.GetAssignableParticipants(f.db, teacher, 1, schemas.PaginationParams{Limit: 10})
		require.NoError(t, err)
		require.Len(t, res.Items, 1)
		assert.Equal(t, "Ann", res.Items[0].Name)
	})

	t.Run("add: unknown user", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.ur.EXPECT().Get(f.db, int64(7)).Return(nil, gorm.ErrRecordNotFound)
		require.ErrorIs(t, f.cs.AddParticipantsToContest(f.db, teacher, 1, []int64{7}), errors.ErrNotFound)
	})

	t.Run("add: already participant", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.ur.EXPECT().Get(f.db, int64(7)).Return(&models.User{ID: 7}, nil)
		f.cr.EXPECT().IsUserParticipant(f.db, int64(1), int64(7)).Return(true, nil)
		require.ErrorIs(t, f.cs.AddParticipantsToContest(f.db, teacher, 1, []int64{7}), errors.ErrAlreadyParticipant)
	})

	t.Run("add: success", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.ur.EXPECT().Get(f.db, gomock.Any()).Return(&models.User{}, nil).Times(2)
		f.cr.EXPECT().IsUserParticipant(f.db, int64(1), gomock.Any()).Return(false, nil).Times(2)
		f.cr.EXPECT().AddParticipantsToContest(f.db, int64(1), []int64{7, 8}).Return(nil)
		require.NoError(t, f.cs.AddParticipantsToContest(f.db, teacher, 1, []int64{7, 8}))
	})

	t.Run("add: forbidden", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, student, types.PermissionEdit, errors.ErrForbidden)
		require.ErrorIs(t, f.cs.AddParticipantsToContest(f.db, student, 1, []int64{7}), errors.ErrForbidden)
	})

	t.Run("remove: not a participant", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().IsUserParticipant(f.db, int64(1), int64(7)).Return(false, nil)
		require.ErrorIs(t, f.cs.RemoveParticipantsFromContest(f.db, teacher, 1, []int64{7}), errors.ErrNotContestParticipant)
	})

	t.Run("remove: success", func(t *testing.T) {
		f := newContestFixture(t)
		f.expectPermission(contest, teacher, types.PermissionEdit, nil)
		f.cr.EXPECT().IsUserParticipant(f.db, int64(1), int64(7)).Return(true, nil)
		f.cr.EXPECT().RemoveParticipantsFromContest(f.db, int64(1), []int64{7}).Return(nil)
		require.NoError(t, f.cs.RemoveParticipantsFromContest(f.db, teacher, 1, []int64{7}))
	})
}

func TestContestService_SimpleDelegates(t *testing.T) {
	f := newContestFixture(t)

	f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(nil, gorm.ErrRecordNotFound)
	in, err := f.cs.IsTaskInContest(f.db, 1, 9)
	require.NoError(t, err)
	assert.False(t, in)

	f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(&models.ContestTask{}, nil)
	in, err = f.cs.IsTaskInContest(f.db, 1, 9)
	require.NoError(t, err)
	assert.True(t, in)

	dbErr := stderrors.New("db")
	f.cr.EXPECT().GetContestTask(f.db, int64(1), int64(9)).Return(nil, dbErr)
	_, err = f.cs.IsTaskInContest(f.db, 1, 9)
	require.ErrorIs(t, err, dbErr)

	f.cr.EXPECT().IsUserParticipant(f.db, int64(1), int64(3)).Return(true, nil)
	p, err := f.cs.IsUserParticipant(f.db, 1, 3)
	require.NoError(t, err)
	assert.True(t, p)

	f.cr.EXPECT().GetTaskContests(f.db, int64(9)).Return([]int64{1, 2}, nil)
	ids, err := f.cs.GetTaskContests(f.db, 9)
	require.NoError(t, err)
	assert.Equal(t, []int64{1, 2}, ids)
}

func TestContestService_GetContestsCreatedByUser(t *testing.T) {
	f := newContestFixture(t)
	now := time.Now()
	f.cr.EXPECT().GetAllForCreator(f.db, int64(2), gomock.Any()).DoAndReturn(
		func(_ any, _ int64, p schemas.PaginationParams) ([]repository.ContestDetailed, int64, error) {
			assert.NotEmpty(t, p.Sort, "a default sort is applied")
			return []repository.ContestDetailed{{
				Contest:          models.Contest{ID: 1, Name: "C", StartAt: now.Add(time.Hour), IsPublic: true},
				ParticipantCount: 4, TaskCount: 2,
			}}, 1, nil
		})

	res, err := f.cs.GetContestsCreatedByUser(f.db, 2, schemas.PaginationParams{Limit: 10})
	require.NoError(t, err)
	require.Len(t, res.Items, 1)
	assert.Equal(t, types.ContestStatusUpcoming, res.Items[0].Status)
	assert.True(t, res.Items[0].IsPublic)
	assert.Equal(t, int64(4), res.Items[0].ParticipantCount)
}
