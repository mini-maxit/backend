package service_test

import (
	stderrors "errors"
	"testing"
	"time"

	"github.com/mini-maxit/backend/internal/database"
	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	"github.com/mini-maxit/backend/package/filestorage"
	mock_repository "github.com/mini-maxit/backend/package/repository/mocks"
	"github.com/mini-maxit/backend/package/service"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"
)

var (
	studentUser = &schemas.User{ID: 2, Role: types.UserRoleStudent}
	teacherUser = &schemas.User{ID: 3, Role: types.UserRoleTeacher}
	adminUser   = &schemas.User{ID: 1, Role: types.UserRoleAdmin}
)

const (
	testTaskTitle             = "Test Task"
	sortIDAsc                 = "id:asc"
	testTaskOneTitle          = "Task 1"
	testDescriptionFilename   = "description.pdf"
	testDescriptionFilePath   = "task/1/description.pdf"
	testInputFilename         = "1.in"
	testInputFilePath         = "task/1/input/1.in"
	testOutputFilename        = "1.out"
	testOutputFilePath        = "task/1/output/1.out"
	testBucket                = "maxit"
	testFilestorageServerType = "filestorage"
)

func TestCreateTask(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	ur := mock_repository.NewMockUserRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, acs)
	t.Run("Success", func(t *testing.T) {
		task := &schemas.Task{
			Title:     testTaskTitle,
			CreatedBy: adminUser.ID,
		}
		ur.EXPECT().Get(gomock.Any(), gomock.Any()).Return(&models.User{ID: 1, Role: types.UserRoleAdmin}, nil).Times(1)
		tr.EXPECT().GetByTitle(db, task.Title).Return(nil, gorm.ErrRecordNotFound).Times(1)
		tr.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(func(_ database.Database, task *models.Task) (int64, error) {
			return int64(1), nil
		}).Times(1)
		acs.EXPECT().GrantOwnerAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)

		taskID, err := ts.Create(db, adminUser, task)
		require.NoError(t, err)
		assert.NotEqual(t, 0, taskID)
	})

	t.Run("Non unique title", func(t *testing.T) {
		task := &schemas.Task{
			Title:     testTaskTitle,
			CreatedBy: adminUser.ID,
		}
		tr.EXPECT().GetByTitle(db, task.Title).Return(&models.Task{
			ID:        task.ID,
			Title:     task.Title,
			CreatedBy: task.CreatedBy,
		}, nil).Times(1)
		taskID, err := ts.Create(db, adminUser, task)
		require.ErrorIs(t, err, errors.ErrTaskExists)
		assert.Equal(t, int64(0), taskID)
	})

	t.Run("Not authorized", func(t *testing.T) {
		taskID, err := ts.Create(db, studentUser, &schemas.Task{
			Title:     "Test Student Task",
			CreatedBy: studentUser.ID,
		})
		require.ErrorIs(t, err, errors.ErrForbidden)
		assert.Equal(t, int64(0), taskID)
	})
}

func TestGetTaskByTitle(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, nil)

	t.Run("Success", func(t *testing.T) {
		taskID := int64(1)
		task := &schemas.Task{
			Title:     testTaskTitle,
			CreatedBy: adminUser.ID,
		}
		tr.EXPECT().GetByTitle(db, task.Title).Return(&models.Task{
			ID:        taskID,
			Title:     task.Title,
			CreatedBy: task.CreatedBy,
		}, nil).Times(1)
		taskResp, err := ts.GetByTitle(db, task.Title)
		require.NoError(t, err)
		assert.Equal(t, task.Title, taskResp.Title)
		assert.Equal(t, task.CreatedBy, taskResp.CreatedBy)
	})

	t.Run("Nonexistent task", func(t *testing.T) {
		taskTitle := "Nonexistent Task"
		tr.EXPECT().GetByTitle(db, taskTitle).Return(nil, errors.ErrTaskNotFound).Times(1)
		task, err := ts.GetByTitle(db, taskTitle)
		require.ErrorIs(t, err, errors.ErrTaskNotFound)
		assert.Nil(t, task)
	})
}

func TestGetTask(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	cr := mock_repository.NewMockContestRepository(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)
	fsMock := filestorage.NewMockFileStorageService(ctrl)
	fsMock.EXPECT().GetSignedFileURL(gomock.Any(), gomock.Any()).
		Return("http://localhost:8888/buckets/maxit/path?expires=9999999999&signature=fakesig", nil).
		AnyTimes()
	ts := service.NewTaskService(fsMock, fr, tr, io, ur, gr, nil, cr, acs)

	taskID := int64(7)
	contestID := int64(5)
	taskModel := &models.Task{ID: taskID, Title: testTaskTitle, CreatedBy: adminUser.ID}

	t.Run("collaborator can get", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(taskModel, nil).Times(1)
		acs.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, teacherUser, types.PermissionEdit).Return(nil).Times(1)

		taskResp, err := ts.Get(db, teacherUser, taskID)
		require.NoError(t, err)
		assert.Equal(t, testTaskTitle, taskResp.Title)
	})

	t.Run("student without permission and not in any contest is forbidden", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(taskModel, nil).Times(1)
		acs.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, studentUser, types.PermissionEdit).Return(errors.ErrForbidden).Times(1)
		cr.EXPECT().GetTaskContests(db, taskID).Return([]int64{contestID}, nil).Times(1)
		cr.EXPECT().IsUserParticipant(db, contestID, studentUser.ID).Return(false, nil).Times(1)

		taskResp, err := ts.Get(db, studentUser, taskID)
		require.ErrorIs(t, err, errors.ErrForbidden)
		assert.Nil(t, taskResp)
	})

	t.Run("contest participant can get a started task", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(taskModel, nil).Times(1)
		acs.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, studentUser, types.PermissionEdit).Return(errors.ErrForbidden).Times(1)
		cr.EXPECT().GetTaskContests(db, taskID).Return([]int64{contestID}, nil).Times(1)
		cr.EXPECT().IsUserParticipant(db, contestID, studentUser.ID).Return(true, nil).Times(1)
		cr.EXPECT().GetContestTask(db, contestID, taskID).Return(&models.ContestTask{ContestID: contestID, TaskID: taskID, StartAt: time.Now().Add(-time.Hour)}, nil).Times(1)

		taskResp, err := ts.Get(db, studentUser, taskID)
		require.NoError(t, err)
		assert.Equal(t, taskID, taskResp.ID)
	})

	t.Run("contest participant cannot get a task that has not started", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(taskModel, nil).Times(1)
		acs.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, studentUser, types.PermissionEdit).Return(errors.ErrForbidden).Times(1)
		cr.EXPECT().GetTaskContests(db, taskID).Return([]int64{contestID}, nil).Times(1)
		cr.EXPECT().IsUserParticipant(db, contestID, studentUser.ID).Return(true, nil).Times(1)
		cr.EXPECT().GetContestTask(db, contestID, taskID).Return(&models.ContestTask{ContestID: contestID, TaskID: taskID, StartAt: time.Now().Add(time.Hour)}, nil).Times(1)

		taskResp, err := ts.Get(db, studentUser, taskID)
		require.ErrorIs(t, err, errors.ErrForbidden)
		assert.Nil(t, taskResp)
	})

	t.Run("Fail with non existent task", func(t *testing.T) {
		tr.EXPECT().Get(db, int64(0)).Return(nil, gorm.ErrRecordNotFound).Times(1)
		taskResp, err := ts.Get(db, adminUser, 0)
		require.ErrorIs(t, err, errors.ErrNotFound)
		assert.Nil(t, taskResp)
	})
}

func TestDeleteTask(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, acs)
	taskID := int64(1)

	t.Run("Success for admin", func(t *testing.T) {
		tr.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil).Times(1)
		tr.EXPECT().Get(gomock.Any(), gomock.Any()).Return(&models.Task{
			ID: taskID,
		}, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		err := ts.Delete(db, adminUser, taskID)
		require.NoError(t, err)
	})

	t.Run("Nonexistent task", func(t *testing.T) {
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		tr.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(gorm.ErrRecordNotFound).Times(1)
		tr.EXPECT().Get(gomock.Any(), gomock.Any()).Return(&models.Task{
			ID: taskID,
		}, nil).Times(1)
		err := ts.Delete(db, adminUser, 0)
		require.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("Not authorized", func(t *testing.T) {
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errors.ErrForbidden).Times(1)
		tr.EXPECT().Get(gomock.Any(), gomock.Any()).Return(&models.Task{
			ID: taskID,
		}, nil).Times(1)
		err := ts.Delete(db, studentUser, taskID)
		require.ErrorIs(t, err, errors.ErrForbidden)
	})
}

func TestEditTask(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, acs)
	taskID := int64(1)

	t.Run("Success", func(t *testing.T) {
		task := &schemas.Task{
			Title:     testTaskTitle,
			CreatedBy: adminUser.ID,
		}
		tr.EXPECT().Get(db, taskID).Return(&models.Task{
			ID:        taskID,
			Title:     task.Title,
			CreatedBy: task.CreatedBy,
		}, nil).Times(1)
		tr.EXPECT().Edit(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		newTitle := "Updated Task"
		updatedTask := &schemas.EditTask{Title: &newTitle}
		err := ts.Edit(db, adminUser, taskID, updatedTask)
		require.NoError(t, err)
	})

	t.Run("Nonexistent task", func(t *testing.T) {
		newTitle := "Updated Task"
		updatedTask := &schemas.EditTask{Title: &newTitle}
		tr.EXPECT().Get(db, int64(0)).Return(nil, errors.ErrTaskNotFound).Times(1)
		err := ts.Edit(db, adminUser, 0, updatedTask)
		require.ErrorIs(t, err, errors.ErrTaskNotFound)
	})
}

func TestGetAllCreatedTasks(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, nil)
	taskID := int64(1)
	queryParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: sortIDAsc}

	t.Run("No tasks", func(t *testing.T) {
		tr.EXPECT().GetAllCreated(
			db,
			adminUser.ID,
			queryParams,
		).Return([]models.Task{}, int64(0), nil).Times(1)
		result, err := ts.GetAllCreated(db, adminUser, queryParams)
		require.NoError(t, err)
		assert.Empty(t, result.Items)
		assert.Equal(t, 0, result.Pagination.TotalItems)
	})

	t.Run("Success with admin", func(t *testing.T) {
		task := &schemas.Task{
			Title:     testTaskTitle,
			CreatedBy: adminUser.ID,
		}
		tr.EXPECT().GetAllCreated(
			db,
			adminUser.ID,
			queryParams,
		).Return([]models.Task{
			{
				ID:        taskID,
				Title:     task.Title,
				CreatedBy: task.CreatedBy,
			},
		}, int64(1), nil).Times(1)
		result, err := ts.GetAllCreated(db, adminUser, queryParams)
		require.NoError(t, err)
		assert.NotEmpty(t, result.Items)
		assert.Len(t, result.Items, 1)
		assert.Equal(t, task.Title, result.Items[0].Title)
		assert.Equal(t, task.CreatedBy, result.Items[0].CreatedBy)
		assert.Equal(t, 1, result.Pagination.TotalItems)
	})

	t.Run("Success with teacher", func(t *testing.T) {
		task := &schemas.Task{
			Title:     "Teacher Task",
			CreatedBy: teacherUser.ID,
		}
		tr.EXPECT().GetAllCreated(
			db,
			teacherUser.ID,
			queryParams,
		).Return([]models.Task{
			{
				ID:        taskID,
				Title:     task.Title,
				CreatedBy: task.CreatedBy,
			},
		}, int64(1), nil).Times(1)
		result, err := ts.GetAllCreated(db, teacherUser, queryParams)
		require.NoError(t, err)
		assert.NotEmpty(t, result.Items)
		assert.Len(t, result.Items, 1)
		assert.Equal(t, task.Title, result.Items[0].Title)
		assert.Equal(t, task.CreatedBy, result.Items[0].CreatedBy)
		assert.Equal(t, 1, result.Pagination.TotalItems)
	})

	t.Run("Different teachers", func(t *testing.T) {
		task := &schemas.Task{
			Title:     "Teacher Task 2",
			CreatedBy: teacherUser.ID,
		}
		tr.EXPECT().GetAllCreated(
			db,
			teacherUser.ID,
			queryParams,
		).Return([]models.Task{
			{
				ID:        taskID,
				Title:     task.Title,
				CreatedBy: task.CreatedBy,
			},
		}, int64(1), nil).Times(1)
		result, err := ts.GetAllCreated(db, teacherUser, queryParams)
		require.NoError(t, err)
		assert.NotEmpty(t, result.Items)
		assert.Len(t, result.Items, 1)
		assert.Equal(t, task.Title, result.Items[0].Title)
		assert.Equal(t, task.CreatedBy, result.Items[0].CreatedBy)
		assert.Equal(t, 1, result.Pagination.TotalItems)
	})

	t.Run("Not authorized", func(t *testing.T) {
		result, err := ts.GetAllCreated(db, studentUser, queryParams)
		require.ErrorIs(t, err, errors.ErrForbidden)
		assert.Empty(t, result.Items)
		assert.Equal(t, 0, result.Pagination.TotalItems)
	})
}

func TestGetLimits(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	db := &testutils.MockDatabase{}
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, nil)
	taskID := int64(1)

	t.Run("Success", func(t *testing.T) {
		io.EXPECT().GetByTask(db, taskID).Return([]models.TestCase{{
			ID:            1,
			TaskID:        taskID,
			Order:         1,
			TimeLimitMs:   10,
			MemoryLimitKB: 10,
		}}, nil).Times(1)
		tr.EXPECT().Get(db, taskID).Return(&models.Task{
			ID: 1,
		}, nil).Times(1)

		result, err := ts.GetLimits(db, teacherUser, taskID)
		require.NoError(t, err)
		assert.Len(t, result, 1)
	})
}

func TestPutLimit(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)
	db := &testutils.MockDatabase{}
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, acs)
	taskID := int64(1)
	ioID := int64(1)
	testCase := &models.TestCase{
		ID:            ioID,
		TaskID:        taskID,
		Order:         1,
		TimeLimitMs:   10,
		MemoryLimitKB: 10,
	}

	t.Run("Success", func(t *testing.T) {
		io.EXPECT().GetTestCaseID(db, taskID, testCase.Order).Return(testCase.ID, nil).Times(1)
		io.EXPECT().Get(db, ioID).Return(testCase, nil).Times(1)
		tr.EXPECT().Get(db, taskID).Return(&models.Task{
			ID:        taskID,
			CreatedBy: teacherUser.ID,
		}, nil).Times(1)

		newLimits := schemas.PutTestCaseLimitsRequest{
			Limits: []schemas.PutTestCase{
				{
					Order:       1,
					TimeLimit:   20,
					MemoryLimit: 20,
				},
			},
		}
		expectedModel := &models.TestCase{
			ID:            ioID,
			TaskID:        taskID,
			Order:         testCase.Order,
			TimeLimitMs:   newLimits.Limits[0].TimeLimit,
			MemoryLimitKB: newLimits.Limits[0].MemoryLimit,
		}
		io.EXPECT().Put(db, expectedModel).Return(nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)

		err := ts.PutLimits(db, teacherUser, taskID, newLimits)
		require.NoError(t, err)
	})
}

func TestGetMyLiveTasks(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	tr := mock_repository.NewMockTaskRepository(ctrl)
	cr := mock_repository.NewMockContestRepository(ctrl)
	sr := mock_repository.NewMockSubmissionRepository(ctrl)
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, sr, cr, nil)

	paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0}

	t.Run("Success with no tasks", func(t *testing.T) {
		tr.EXPECT().GetLiveAssignedTasksGroupedByContest(db, studentUser.ID, paginationParams.Limit, paginationParams.Offset).Return(map[int64][]models.Task{}, nil).Times(1)

		result, err := ts.GetMyLiveTasks(db, studentUser, paginationParams)
		require.NoError(t, err)
		assert.NotNil(t, result)
		assert.Empty(t, result.Contests)
	})

	t.Run("Success with tasks in one contest", func(t *testing.T) {
		contestID := int64(1)
		taskID := int64(1)
		contestTasksMap := map[int64][]models.Task{
			contestID: {
				{ID: taskID, Title: testTaskOneTitle, CreatedBy: teacherUser.ID},
			},
		}
		contest := &models.Contest{
			ID:   contestID,
			Name: testContestName,
		}

		tr.EXPECT().GetLiveAssignedTasksGroupedByContest(db, studentUser.ID, paginationParams.Limit, paginationParams.Offset).Return(contestTasksMap, nil).Times(1)
		cr.EXPECT().Get(db, contestID).Return(contest, nil).Times(1)
		sr.EXPECT().GetAttemptCountForTaskByUser(db, contestID, taskID, studentUser.ID).Return(2, nil).Times(1)
		sr.EXPECT().GetBestScoreForTaskByUser(db, contestID, taskID, studentUser.ID).Return(float64(80.0), nil).Times(1)

		result, err := ts.GetMyLiveTasks(db, studentUser, paginationParams)
		require.NoError(t, err)
		assert.NotNil(t, result)
		assert.Len(t, result.Contests, 1)
		assert.Equal(t, contestID, result.Contests[0].ContestID)
		assert.Equal(t, testContestName, result.Contests[0].ContestName)
		assert.Len(t, result.Contests[0].Tasks, 1)
		assert.Equal(t, taskID, result.Contests[0].Tasks[0].ID)
		assert.Equal(t, 2, result.Contests[0].Tasks[0].AttemptsSummary.AttemptCount)
		assert.InEpsilon(t, float64(80.0), result.Contests[0].Tasks[0].AttemptsSummary.BestScore, 0.001)
	})

	t.Run("Success with no attempts", func(t *testing.T) {
		contestID := int64(1)
		taskID := int64(1)
		contestTasksMap := map[int64][]models.Task{
			contestID: {
				{ID: taskID, Title: testTaskOneTitle, CreatedBy: teacherUser.ID},
			},
		}
		contest := &models.Contest{
			ID:   contestID,
			Name: testContestName,
		}

		tr.EXPECT().GetLiveAssignedTasksGroupedByContest(db, studentUser.ID, paginationParams.Limit, paginationParams.Offset).Return(contestTasksMap, nil).Times(1)
		cr.EXPECT().Get(db, contestID).Return(contest, nil).Times(1)
		sr.EXPECT().GetAttemptCountForTaskByUser(db, contestID, taskID, studentUser.ID).Return(0, nil).Times(1)
		// GetBestScoreForTaskByUser should NOT be called when attemptCount is 0

		result, err := ts.GetMyLiveTasks(db, studentUser, paginationParams)
		require.NoError(t, err)
		assert.NotNil(t, result)
		assert.Len(t, result.Contests, 1)
		assert.Equal(t, 0, result.Contests[0].Tasks[0].AttemptsSummary.AttemptCount)
		assert.InDelta(t, float64(0), result.Contests[0].Tasks[0].AttemptsSummary.BestScore, 0.001)
	})

	t.Run("Error getting live tasks", func(t *testing.T) {
		tr.EXPECT().GetLiveAssignedTasksGroupedByContest(db, studentUser.ID, paginationParams.Limit, paginationParams.Offset).Return(nil, gorm.ErrInvalidDB).Times(1)

		result, err := ts.GetMyLiveTasks(db, studentUser, paginationParams)
		require.Error(t, err)
		assert.Nil(t, result)
	})

	t.Run("Error getting contest skips contest", func(t *testing.T) {
		contestID := int64(1)
		taskID := int64(1)
		contestTasksMap := map[int64][]models.Task{
			contestID: {
				{ID: taskID, Title: testTaskOneTitle, CreatedBy: teacherUser.ID},
			},
		}

		tr.EXPECT().GetLiveAssignedTasksGroupedByContest(db, studentUser.ID, paginationParams.Limit, paginationParams.Offset).Return(contestTasksMap, nil).Times(1)
		cr.EXPECT().Get(db, contestID).Return(nil, gorm.ErrRecordNotFound).Times(1)

		result, err := ts.GetMyLiveTasks(db, studentUser, paginationParams)
		require.NoError(t, err)
		assert.NotNil(t, result)
		// Contest should be skipped due to error
		assert.Empty(t, result.Contests)
	})

	t.Run("Error getting attempt count skips task", func(t *testing.T) {
		contestID := int64(1)
		taskID := int64(1)
		contestTasksMap := map[int64][]models.Task{
			contestID: {
				{ID: taskID, Title: testTaskOneTitle, CreatedBy: teacherUser.ID},
			},
		}
		contest := &models.Contest{
			ID:   contestID,
			Name: testContestName,
		}

		tr.EXPECT().GetLiveAssignedTasksGroupedByContest(db, studentUser.ID, paginationParams.Limit, paginationParams.Offset).Return(contestTasksMap, nil).Times(1)
		cr.EXPECT().Get(db, contestID).Return(contest, nil).Times(1)
		sr.EXPECT().GetAttemptCountForTaskByUser(db, contestID, taskID, studentUser.ID).Return(0, gorm.ErrInvalidDB).Times(1)

		result, err := ts.GetMyLiveTasks(db, studentUser, paginationParams)
		require.NoError(t, err)
		assert.NotNil(t, result)
		assert.Len(t, result.Contests, 1)
		// Task should be skipped due to error
		assert.Empty(t, result.Contests[0].Tasks)
	})

	t.Run("Error getting best score skips task", func(t *testing.T) {
		contestID := int64(1)
		taskID := int64(1)
		contestTasksMap := map[int64][]models.Task{
			contestID: {
				{ID: taskID, Title: testTaskOneTitle, CreatedBy: teacherUser.ID},
			},
		}
		contest := &models.Contest{
			ID:   contestID,
			Name: testContestName,
		}

		tr.EXPECT().GetLiveAssignedTasksGroupedByContest(db, studentUser.ID, paginationParams.Limit, paginationParams.Offset).Return(contestTasksMap, nil).Times(1)
		cr.EXPECT().Get(db, contestID).Return(contest, nil).Times(1)
		sr.EXPECT().GetAttemptCountForTaskByUser(db, contestID, taskID, studentUser.ID).Return(2, nil).Times(1)
		sr.EXPECT().GetBestScoreForTaskByUser(db, contestID, taskID, studentUser.ID).Return(float64(0), gorm.ErrInvalidDB).Times(1)

		result, err := ts.GetMyLiveTasks(db, studentUser, paginationParams)
		require.NoError(t, err)
		assert.NotNil(t, result)
		assert.Len(t, result.Contests, 1)
		// Task should be skipped due to error
		assert.Empty(t, result.Contests[0].Tasks)
	})
}

func TestProcessAndUpload(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	db := &testutils.MockDatabase{}
	fsMock := filestorage.NewMockFileStorageService(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)

	ts := service.NewTaskService(fsMock, fr, tr, io, ur, gr, nil, nil, acs)

	taskID := int64(1)
	archivePath := "/test/archive.zip"
	task := &models.Task{
		ID:        taskID,
		Title:     testTaskTitle,
		CreatedBy: teacherUser.ID,
	}

	t.Run("Success", func(t *testing.T) {
		uploadedFiles := &filestorage.UploadedTaskFiles{
			DescriptionFile: filestorage.UploadedFile{
				Filename:   testDescriptionFilename,
				Path:       testDescriptionFilePath,
				Bucket:     testBucket,
				ServerType: testFilestorageServerType,
			},
			InputFiles: []filestorage.UploadedFile{
				{Filename: testInputFilename, Path: testInputFilePath, Bucket: testBucket, ServerType: testFilestorageServerType},
			},
			OutputFiles: []filestorage.UploadedFile{
				{Filename: testOutputFilename, Path: testOutputFilePath, Bucket: testBucket, ServerType: testFilestorageServerType},
			},
		}

		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(nil).Times(1)
		fsMock.EXPECT().UploadTask(taskID, archivePath).Return(uploadedFiles, nil).Times(1)
		fr.EXPECT().Create(db, gomock.Any()).Return(nil).Times(3) // description, input, output files
		tr.EXPECT().Edit(db, taskID, gomock.Any()).Return(nil).Times(1)
		io.EXPECT().GetByTask(db, taskID).Return(nil, nil).Times(1)
		io.EXPECT().DeleteAll(db, taskID).Return(nil).Times(1)
		io.EXPECT().Create(db, gomock.Any()).Return(nil).Times(1)

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.NoError(t, err)
	})

	t.Run("Permission denied", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errors.ErrForbidden).Times(1)

		err := ts.ProcessAndUpload(db, studentUser, taskID, archivePath)
		require.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("Task not found", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(nil, gorm.ErrRecordNotFound).Times(1)

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("Invalid archive structure", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(stderrors.New("invalid archive")).Times(1)

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to validate archive structure")
	})

	t.Run("Upload task error", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(nil).Times(1)
		fsMock.EXPECT().UploadTask(taskID, archivePath).Return(nil, stderrors.New("upload failed")).Times(1)

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to upload task archive")
	})

	t.Run("Save description file error", func(t *testing.T) {
		uploadedFiles := &filestorage.UploadedTaskFiles{
			DescriptionFile: filestorage.UploadedFile{
				Filename: testDescriptionFilename,
				Path:     testDescriptionFilePath,
			},
			InputFiles:  []filestorage.UploadedFile{},
			OutputFiles: []filestorage.UploadedFile{},
		}

		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(nil).Times(1)
		fsMock.EXPECT().UploadTask(taskID, archivePath).Return(uploadedFiles, nil).Times(1)
		fr.EXPECT().Create(db, gomock.Any()).Return(gorm.ErrInvalidDB).Times(1)

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to save description file")
	})

	t.Run("Update task error", func(t *testing.T) {
		uploadedFiles := &filestorage.UploadedTaskFiles{
			DescriptionFile: filestorage.UploadedFile{
				Filename: testDescriptionFilename,
				Path:     testDescriptionFilePath,
			},
			InputFiles:  []filestorage.UploadedFile{},
			OutputFiles: []filestorage.UploadedFile{},
		}

		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(nil).Times(1)
		fsMock.EXPECT().UploadTask(taskID, archivePath).Return(uploadedFiles, nil).Times(1)
		fr.EXPECT().Create(db, gomock.Any()).Return(nil).Times(1)
		tr.EXPECT().Edit(db, taskID, gomock.Any()).Return(gorm.ErrInvalidDB).Times(1)

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to update task with description file")
	})

	t.Run("Save input file error", func(t *testing.T) {
		uploadedFiles := &filestorage.UploadedTaskFiles{
			DescriptionFile: filestorage.UploadedFile{
				Filename: testDescriptionFilename,
				Path:     testDescriptionFilePath,
			},
			InputFiles: []filestorage.UploadedFile{
				{Filename: testInputFilename, Path: testInputFilePath},
			},
			OutputFiles: []filestorage.UploadedFile{
				{Filename: testOutputFilename, Path: testOutputFilePath},
			},
		}

		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(nil).Times(1)
		fsMock.EXPECT().UploadTask(taskID, archivePath).Return(uploadedFiles, nil).Times(1)
		fr.EXPECT().Create(db, gomock.Any()).Return(nil).Times(1) // description file
		tr.EXPECT().Edit(db, taskID, gomock.Any()).Return(nil).Times(1)
		io.EXPECT().GetByTask(db, taskID).Return(nil, nil).Times(1)
		io.EXPECT().DeleteAll(db, taskID).Return(nil).Times(1)
		fr.EXPECT().Create(db, gomock.Any()).Return(gorm.ErrInvalidDB).Times(1) // input file

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to save input file")
	})

	t.Run("Save output file error", func(t *testing.T) {
		uploadedFiles := &filestorage.UploadedTaskFiles{
			DescriptionFile: filestorage.UploadedFile{
				Filename: testDescriptionFilename,
				Path:     testDescriptionFilePath,
			},
			InputFiles: []filestorage.UploadedFile{
				{Filename: testInputFilename, Path: testInputFilePath},
			},
			OutputFiles: []filestorage.UploadedFile{
				{Filename: testOutputFilename, Path: testOutputFilePath},
			},
		}

		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(nil).Times(1)
		fsMock.EXPECT().UploadTask(taskID, archivePath).Return(uploadedFiles, nil).Times(1)
		fr.EXPECT().Create(db, gomock.Any()).Return(nil).Times(2) // description file + input file
		tr.EXPECT().Edit(db, taskID, gomock.Any()).Return(nil).Times(1)
		io.EXPECT().GetByTask(db, taskID).Return(nil, nil).Times(1)
		io.EXPECT().DeleteAll(db, taskID).Return(nil).Times(1)
		fr.EXPECT().Create(db, gomock.Any()).Return(gorm.ErrInvalidDB).Times(1) // output file

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to save output file")
	})

	t.Run("Create test case error", func(t *testing.T) {
		uploadedFiles := &filestorage.UploadedTaskFiles{
			DescriptionFile: filestorage.UploadedFile{
				Filename: testDescriptionFilename,
				Path:     testDescriptionFilePath,
			},
			InputFiles: []filestorage.UploadedFile{
				{Filename: testInputFilename, Path: testInputFilePath},
			},
			OutputFiles: []filestorage.UploadedFile{
				{Filename: testOutputFilename, Path: testOutputFilePath},
			},
		}

		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(nil).Times(1)
		fsMock.EXPECT().UploadTask(taskID, archivePath).Return(uploadedFiles, nil).Times(1)
		fr.EXPECT().Create(db, gomock.Any()).Return(nil).Times(3) // description + input + output files
		tr.EXPECT().Edit(db, taskID, gomock.Any()).Return(nil).Times(1)
		io.EXPECT().GetByTask(db, taskID).Return(nil, nil).Times(1)
		io.EXPECT().DeleteAll(db, taskID).Return(nil).Times(1)
		io.EXPECT().Create(db, gomock.Any()).Return(gorm.ErrInvalidDB).Times(1)

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to save input output")
	})

	t.Run("Success with multiple input output files", func(t *testing.T) {
		uploadedFiles := &filestorage.UploadedTaskFiles{
			DescriptionFile: filestorage.UploadedFile{
				Filename: testDescriptionFilename,
				Path:     testDescriptionFilePath,
			},
			InputFiles: []filestorage.UploadedFile{
				{Filename: testInputFilename, Path: testInputFilePath},
				{Filename: "2.in", Path: "task/1/input/2.in"},
				{Filename: "3.in", Path: "task/1/input/3.in"},
			},
			OutputFiles: []filestorage.UploadedFile{
				{Filename: testOutputFilename, Path: testOutputFilePath},
				{Filename: "2.out", Path: "task/1/output/2.out"},
				{Filename: "3.out", Path: "task/1/output/3.out"},
			},
		}

		tr.EXPECT().Get(db, taskID).Return(task, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(nil).Times(1)
		fsMock.EXPECT().UploadTask(taskID, archivePath).Return(uploadedFiles, nil).Times(1)
		fr.EXPECT().Create(db, gomock.Any()).Return(nil).Times(7) // 1 description + 3 input + 3 output
		tr.EXPECT().Edit(db, taskID, gomock.Any()).Return(nil).Times(1)
		io.EXPECT().GetByTask(db, taskID).Return(nil, nil).Times(1)
		io.EXPECT().DeleteAll(db, taskID).Return(nil).Times(1)
		io.EXPECT().Create(db, gomock.Any()).Return(nil).Times(3) // 3 test cases

		err := ts.ProcessAndUpload(db, teacherUser, taskID, archivePath)
		require.NoError(t, err)
	})

	t.Run("New archive replaces test cases and keeps their limits", func(t *testing.T) {
		file := filestorage.UploadedFile{Filename: testInputFilename, Path: testInputFilePath}
		uploadedFiles := &filestorage.UploadedTaskFiles{
			InputFiles:  []filestorage.UploadedFile{file, file},
			OutputFiles: []filestorage.UploadedFile{file, file},
		}
		tr.EXPECT().Get(db, taskID).Return(task, nil)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
		fsMock.EXPECT().ValidateArchiveStructure(archivePath).Return(nil)
		fsMock.EXPECT().UploadTask(taskID, archivePath).Return(uploadedFiles, nil)
		fr.EXPECT().Create(db, gomock.Any()).Return(nil).Times(5)
		tr.EXPECT().Edit(db, taskID, gomock.Any()).Return(nil)

		var created []models.TestCase
		gomock.InOrder(
			io.EXPECT().GetByTask(db, taskID).Return([]models.TestCase{{Order: 1, TimeLimitMs: 5000, MemoryLimitKB: 64000}}, nil),
			io.EXPECT().DeleteAll(db, taskID).Return(nil),
			io.EXPECT().Create(db, gomock.Any()).DoAndReturn(func(_ any, testCase *models.TestCase) error {
				created = append(created, *testCase)
				return nil
			}).Times(2),
		)

		require.NoError(t, ts.ProcessAndUpload(db, teacherUser, taskID, archivePath))
		assert.Equal(t, int64(5000), created[0].TimeLimitMs)
		assert.Equal(t, int64(64000), created[0].MemoryLimitKB)
		assert.Equal(t, int64(1000), created[1].TimeLimitMs)
	})
}

func TestGetLimitsNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	db := &testutils.MockDatabase{}
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, nil)
	taskID := int64(1)

	t.Run("Task not found", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(nil, gorm.ErrRecordNotFound).Times(1)

		result, err := ts.GetLimits(db, teacherUser, taskID)
		require.ErrorIs(t, err, errors.ErrNotFound)
		assert.Nil(t, result)
	})

	t.Run("Error getting test cases", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(&models.Task{ID: taskID}, nil).Times(1)
		io.EXPECT().GetByTask(db, taskID).Return(nil, gorm.ErrInvalidDB).Times(1)

		result, err := ts.GetLimits(db, teacherUser, taskID)
		require.Error(t, err)
		assert.Nil(t, result)
	})
}

func TestPutLimitsErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	db := &testutils.MockDatabase{}
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	ur := mock_repository.NewMockUserRepository(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, acs)
	taskID := int64(1)

	t.Run("Permission denied", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(&models.Task{ID: taskID}, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errors.ErrForbidden).Times(1)

		newLimits := schemas.PutTestCaseLimitsRequest{
			Limits: []schemas.PutTestCase{
				{Order: 1, TimeLimit: 20, MemoryLimit: 20},
			},
		}
		err := ts.PutLimits(db, studentUser, taskID, newLimits)
		require.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("Task not found", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(nil, gorm.ErrRecordNotFound).Times(1)

		newLimits := schemas.PutTestCaseLimitsRequest{
			Limits: []schemas.PutTestCase{
				{Order: 1, TimeLimit: 20, MemoryLimit: 20},
			},
		}
		err := ts.PutLimits(db, teacherUser, taskID, newLimits)
		require.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("Error getting test case ID", func(t *testing.T) {
		tr.EXPECT().Get(db, taskID).Return(&models.Task{ID: taskID}, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		io.EXPECT().GetTestCaseID(db, taskID, 1).Return(int64(0), gorm.ErrRecordNotFound).Times(1)

		newLimits := schemas.PutTestCaseLimitsRequest{
			Limits: []schemas.PutTestCase{
				{Order: 1, TimeLimit: 20, MemoryLimit: 20},
			},
		}
		err := ts.PutLimits(db, teacherUser, taskID, newLimits)
		require.Error(t, err)
	})

	t.Run("Error getting test case", func(t *testing.T) {
		ioID := int64(1)
		tr.EXPECT().Get(db, taskID).Return(&models.Task{ID: taskID}, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		io.EXPECT().GetTestCaseID(db, taskID, 1).Return(ioID, nil).Times(1)
		io.EXPECT().Get(db, ioID).Return(nil, gorm.ErrRecordNotFound).Times(1)

		newLimits := schemas.PutTestCaseLimitsRequest{
			Limits: []schemas.PutTestCase{
				{Order: 1, TimeLimit: 20, MemoryLimit: 20},
			},
		}
		err := ts.PutLimits(db, teacherUser, taskID, newLimits)
		require.Error(t, err)
	})

	t.Run("Error putting test case", func(t *testing.T) {
		ioID := int64(1)
		testCase := &models.TestCase{
			ID:            ioID,
			TaskID:        taskID,
			Order:         1,
			TimeLimitMs:   10,
			MemoryLimitKB: 10,
		}
		tr.EXPECT().Get(db, taskID).Return(&models.Task{ID: taskID}, nil).Times(1)
		acs.EXPECT().CanUserAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(1)
		io.EXPECT().GetTestCaseID(db, taskID, 1).Return(ioID, nil).Times(1)
		io.EXPECT().Get(db, ioID).Return(testCase, nil).Times(1)
		io.EXPECT().Put(db, gomock.Any()).Return(gorm.ErrInvalidDB).Times(1)

		newLimits := schemas.PutTestCaseLimitsRequest{
			Limits: []schemas.PutTestCase{
				{Order: 1, TimeLimit: 20, MemoryLimit: 20},
			},
		}
		err := ts.PutLimits(db, teacherUser, taskID, newLimits)
		require.Error(t, err)
	})
}

func TestCreateTaskErrors(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ur := mock_repository.NewMockUserRepository(ctrl)
	fr := mock_repository.NewMockFile(ctrl)
	gr := mock_repository.NewMockGroupRepository(ctrl)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	io := mock_repository.NewMockTestCaseRepository(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)
	ts := service.NewTaskService(nil, fr, tr, io, ur, gr, nil, nil, acs)

	t.Run("Error getting task by title", func(t *testing.T) {
		task := &schemas.Task{
			Title:     testTaskTitle,
			CreatedBy: adminUser.ID,
		}
		tr.EXPECT().GetByTitle(db, task.Title).Return(nil, gorm.ErrInvalidDB).Times(1)

		taskID, err := ts.Create(db, adminUser, task)
		require.Error(t, err)
		assert.Equal(t, int64(0), taskID)
	})

	t.Run("Error getting user", func(t *testing.T) {
		task := &schemas.Task{
			Title:     testTaskTitle,
			CreatedBy: adminUser.ID,
		}
		tr.EXPECT().GetByTitle(db, task.Title).Return(nil, gorm.ErrRecordNotFound).Times(1)
		ur.EXPECT().Get(gomock.Any(), adminUser.ID).Return(nil, gorm.ErrRecordNotFound).Times(1)

		taskID, err := ts.Create(db, adminUser, task)
		require.Error(t, err)
		assert.Equal(t, int64(0), taskID)
	})

	t.Run("Error creating task", func(t *testing.T) {
		task := &schemas.Task{
			Title:     testTaskTitle,
			CreatedBy: adminUser.ID,
		}
		tr.EXPECT().GetByTitle(db, task.Title).Return(nil, gorm.ErrRecordNotFound).Times(1)
		ur.EXPECT().Get(gomock.Any(), adminUser.ID).Return(&models.User{ID: adminUser.ID}, nil).Times(1)
		tr.EXPECT().Create(gomock.Any(), gomock.Any()).Return(int64(0), gorm.ErrInvalidDB).Times(1)

		taskID, err := ts.Create(db, adminUser, task)
		require.Error(t, err)
		assert.Equal(t, int64(0), taskID)
	})

	t.Run("Error granting owner access", func(t *testing.T) {
		task := &schemas.Task{
			Title:     testTaskTitle,
			CreatedBy: adminUser.ID,
		}
		tr.EXPECT().GetByTitle(db, task.Title).Return(nil, gorm.ErrRecordNotFound).Times(1)
		ur.EXPECT().Get(gomock.Any(), adminUser.ID).Return(&models.User{ID: adminUser.ID}, nil).Times(1)
		tr.EXPECT().Create(gomock.Any(), gomock.Any()).Return(int64(1), nil).Times(1)
		acs.EXPECT().GrantOwnerAccess(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(gorm.ErrInvalidDB).Times(1)

		taskID, err := ts.Create(db, adminUser, task)
		require.Error(t, err)
		assert.Equal(t, int64(-1), taskID)
	})
}

func TestGetManagedTasks(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	tr := mock_repository.NewMockTaskRepository(ctrl)
	ts := service.NewTaskService(nil, nil, tr, nil, nil, nil, nil, nil, nil)
	params := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: sortIDAsc}

	t.Run("teacher gets own managed tasks", func(t *testing.T) {
		tr.EXPECT().GetAllForCollaborator(db, teacherUser.ID, false, params).
			Return([]models.ManagedTask{{Task: models.Task{ID: 7, Title: testTaskTitle}, PermissionType: types.PermissionEdit}}, int64(1), nil)
		result, err := ts.GetManagedTasks(db, teacherUser, false, params)
		require.NoError(t, err)
		require.Len(t, result.Items, 1)
		assert.Equal(t, int64(7), result.Items[0].ID)
		assert.Equal(t, types.PermissionEdit, result.Items[0].PermissionType)
		assert.Equal(t, 1, result.Pagination.TotalItems)
	})

	t.Run("admin gets all tasks with scope all", func(t *testing.T) {
		tr.EXPECT().GetAllForCollaborator(db, adminUser.ID, true, params).
			Return([]models.ManagedTask{}, int64(0), nil)
		_, err := ts.GetManagedTasks(db, adminUser, true, params)
		require.NoError(t, err)
	})

	t.Run("teacher cannot use scope all", func(t *testing.T) {
		_, err := ts.GetManagedTasks(db, teacherUser, true, params)
		require.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("student is rejected", func(t *testing.T) {
		_, err := ts.GetManagedTasks(db, studentUser, false, params)
		require.Error(t, err)
	})
}

func TestEditTaskLanguages(t *testing.T) {
	db := &testutils.MockDatabase{}
	ctrl := gomock.NewController(t)
	tr := mock_repository.NewMockTaskRepository(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)
	ts := service.NewTaskService(nil, nil, tr, nil, nil, nil, nil, nil, acs)
	tr.EXPECT().Get(db, int64(1)).Return(&models.Task{ID: 1}, nil).Times(2)
	acs.EXPECT().CanUserAccess(db, types.ResourceTypeTask, int64(1), adminUser, types.PermissionEdit).Return(nil).Times(2)
	ids := []int64{2, 3}

	tr.EXPECT().SetLanguages(db, int64(1), ids).Return(nil)
	require.NoError(t, ts.Edit(db, adminUser, 1, &schemas.EditTask{LanguageIDs: &ids}))

	tr.EXPECT().SetLanguages(db, int64(1), ids).Return(gorm.ErrRecordNotFound)
	require.ErrorIs(t, ts.Edit(db, adminUser, 1, &schemas.EditTask{LanguageIDs: &ids}), errors.ErrInvalidLanguage)
}
