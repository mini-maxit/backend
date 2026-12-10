package service_test

import (
	stderrors "errors"
	"testing"

	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	"github.com/mini-maxit/backend/package/filestorage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestSubmit_FullFlow(t *testing.T) {
	db := &testutils.MockDatabase{}
	user := &schemas.User{ID: 4, Role: types.UserRoleTeacher}
	taskID := int64(7)
	s := setupSubmissionServiceTest(t)

	s.taskService.EXPECT().Get(db, user, taskID).Return(&schemas.TaskDetailed{ID: taskID}, nil)
	s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, user, types.PermissionEdit).Return(nil)
	s.submissionRepository.EXPECT().GetLatestForTaskByUser(db, taskID, user.ID).Return(&models.Submission{Order: 2}, nil)
	s.fileStorageService.EXPECT().UploadSolutionFile(taskID, user.ID, 3, "sol.cpp").
		Return(&filestorage.UploadedFile{Filename: "sol.cpp", Path: "p", Bucket: "b"}, nil)
	s.fileRepository.EXPECT().Create(db, gomock.Any()).DoAndReturn(func(_ any, f *models.File) error {
		f.ID = 100
		return nil
	})
	s.submissionRepository.EXPECT().Create(db, gomock.Any()).DoAndReturn(func(_ any, sub *models.Submission) (int64, error) {
		assert.Equal(t, 3, sub.Order, "order is one past the latest submission")
		assert.Equal(t, int64(100), sub.FileID)
		assert.Equal(t, types.SubmissionStatusReceived, sub.Status)
		assert.Nil(t, sub.ContestID)
		return 55, nil
	})

	// createSubmissionResult: one blank test result per test case, each with three file records.
	s.submissionRepository.EXPECT().Get(db, int64(55)).Return(&models.Submission{ID: 55, TaskID: taskID, UserID: user.ID, Order: 3}, nil)
	s.submissionResultRepository.EXPECT().Create(db, gomock.Any()).DoAndReturn(func(_ any, r models.SubmissionResult) (int64, error) {
		assert.Equal(t, types.SubmissionResultCodeUnknown, r.Code)
		return 66, nil
	})
	s.testCaseRepository.EXPECT().GetByTask(db, taskID).Return([]models.TestCase{{ID: 1, Order: 1}, {ID: 2, Order: 2}}, nil)
	out := &filestorage.UploadedFile{Path: "o"}
	s.fileStorageService.EXPECT().GetTestResultStdoutPath(taskID, user.ID, 3, gomock.Any()).Return(out).Times(2)
	s.fileStorageService.EXPECT().GetTestResultStderrPath(taskID, user.ID, 3, gomock.Any()).Return(out).Times(2)
	s.fileStorageService.EXPECT().GetTestResultDiffPath(taskID, user.ID, 3, gomock.Any()).Return(out).Times(2)
	s.fileRepository.EXPECT().Create(db, gomock.Any()).Return(nil).Times(6)
	s.testResultRepository.EXPECT().Create(db, gomock.Any()).DoAndReturn(func(_ any, tr *models.TestResult) error {
		assert.Equal(t, int64(66), tr.SubmissionResultID)
		assert.Equal(t, types.TestResultStatusCodeNotExecuted, tr.StatusCode)
		return nil
	}).Times(2)
	s.queueService.EXPECT().PublishSubmission(db, int64(55), int64(66)).Return(nil)

	id, err := s.service.Submit(db, user, taskID, 1, nil, "sol.cpp")
	require.NoError(t, err)
	assert.Equal(t, int64(55), id)
}

func TestSubmit_Failures(t *testing.T) {
	db := &testutils.MockDatabase{}
	user := &schemas.User{ID: 4, Role: types.UserRoleTeacher}
	taskID := int64(7)
	boom := stderrors.New("boom")

	passAccess := func(s *testSetup) {
		s.taskService.EXPECT().Get(db, user, taskID).Return(&schemas.TaskDetailed{ID: taskID}, nil)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, user, types.PermissionEdit).Return(nil)
		s.submissionRepository.EXPECT().GetLatestForTaskByUser(db, taskID, user.ID).Return(nil, nil)
	}

	t.Run("task lookup fails", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		s.taskService.EXPECT().Get(db, user, taskID).Return(nil, errors.ErrTaskNotFound)
		_, err := s.service.Submit(db, user, taskID, 1, nil, "f")
		assert.ErrorIs(t, err, errors.ErrTaskNotFound)
	})

	t.Run("contest validation fails", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		contestID := int64(5)
		s.taskService.EXPECT().Get(db, user, taskID).Return(&schemas.TaskDetailed{}, nil)
		s.contestService.EXPECT().ValidateContestSubmission(db, contestID, taskID, user.ID).Return(errors.ErrContestEnded)
		_, err := s.service.Submit(db, user, taskID, 1, &contestID, "f")
		assert.ErrorIs(t, err, errors.ErrContestEnded)
	})

	t.Run("upload fails, first submission uses order 1", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		passAccess(s)
		s.fileStorageService.EXPECT().UploadSolutionFile(taskID, user.ID, 1, "f").Return(nil, errors.ErrFileStorageUnavailable)
		_, err := s.service.Submit(db, user, taskID, 1, nil, "f")
		assert.ErrorIs(t, err, errors.ErrFileStorageUnavailable)
	})

	t.Run("queue publish fails", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		passAccess(s)
		s.fileStorageService.EXPECT().UploadSolutionFile(taskID, user.ID, 1, "f").Return(&filestorage.UploadedFile{}, nil)
		s.fileRepository.EXPECT().Create(db, gomock.Any()).Return(nil)
		s.submissionRepository.EXPECT().Create(db, gomock.Any()).Return(int64(55), nil)
		s.submissionRepository.EXPECT().Get(db, int64(55)).Return(&models.Submission{ID: 55, TaskID: taskID}, nil)
		s.submissionResultRepository.EXPECT().Create(db, gomock.Any()).Return(int64(66), nil)
		s.testCaseRepository.EXPECT().GetByTask(db, taskID).Return(nil, nil)
		s.queueService.EXPECT().PublishSubmission(db, int64(55), int64(66)).Return(errors.ErrQueueNotConnected)
		_, err := s.service.Submit(db, user, taskID, 1, nil, "f")
		assert.ErrorIs(t, err, errors.ErrQueueNotConnected)
	})

	t.Run("test result creation fails", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		passAccess(s)
		s.fileStorageService.EXPECT().UploadSolutionFile(taskID, user.ID, 1, "f").Return(&filestorage.UploadedFile{}, nil)
		s.fileRepository.EXPECT().Create(db, gomock.Any()).Return(nil).Times(4)
		s.submissionRepository.EXPECT().Create(db, gomock.Any()).Return(int64(55), nil)
		s.submissionRepository.EXPECT().Get(db, int64(55)).Return(&models.Submission{ID: 55, TaskID: taskID}, nil)
		s.submissionResultRepository.EXPECT().Create(db, gomock.Any()).Return(int64(66), nil)
		s.testCaseRepository.EXPECT().GetByTask(db, taskID).Return([]models.TestCase{{ID: 1}}, nil)
		s.fileStorageService.EXPECT().GetTestResultStdoutPath(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(&filestorage.UploadedFile{})
		s.fileStorageService.EXPECT().GetTestResultStderrPath(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(&filestorage.UploadedFile{})
		s.fileStorageService.EXPECT().GetTestResultDiffPath(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(&filestorage.UploadedFile{})
		s.testResultRepository.EXPECT().Create(db, gomock.Any()).Return(boom)
		_, err := s.service.Submit(db, user, taskID, 1, nil, "f")
		assert.ErrorIs(t, err, boom)
	})
}

func TestGetAllForContest(t *testing.T) {
	db := &testutils.MockDatabase{}
	params := schemas.PaginationParams{Limit: 10}

	t.Run("student is denied", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		_, err := s.service.GetAllForContest(db, 1, nil, &schemas.User{ID: 3, Role: types.UserRoleStudent}, params, "", "")
		assert.ErrorIs(t, err, errors.ErrPermissionDenied)
	})

	t.Run("teacher without contest access is denied", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		u := &schemas.User{ID: 2, Role: types.UserRoleTeacher}
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeContest, int64(1), u, types.PermissionEdit).Return(errors.ErrForbidden)
		_, err := s.service.GetAllForContest(db, 1, nil, u, params, "", "")
		assert.ErrorIs(t, err, errors.ErrPermissionDenied)
	})

	t.Run("admin passes filters through", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		taskID := int64(4)
		s.submissionRepository.EXPECT().GetAllForContest(db, int64(1), &taskID, gomock.Any(), "ann", "sum").
			DoAndReturn(func(_ any, _ int64, _ *int64, p schemas.PaginationParams, _, _ string) ([]models.Submission, int64, error) {
				assert.NotEmpty(t, p.Sort, "default sort applied")
				return []models.Submission{{ID: 1}, {ID: 2}}, 2, nil
			})
		res, err := s.service.GetAllForContest(db, 1, &taskID, &schemas.User{ID: 1, Role: types.UserRoleAdmin}, params, "ann", "sum")
		require.NoError(t, err)
		assert.Len(t, res.Items, 2)
	})

	t.Run("repository error", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		boom := stderrors.New("boom")
		s.submissionRepository.EXPECT().GetAllForContest(db, int64(1), nil, gomock.Any(), "", "").Return(nil, int64(0), boom)
		_, err := s.service.GetAllForContest(db, 1, nil, &schemas.User{ID: 1, Role: types.UserRoleAdmin}, params, "", "")
		assert.ErrorIs(t, err, boom)
	})
}

func TestSubmissionStats(t *testing.T) {
	db := &testutils.MockDatabase{}
	u := &schemas.User{ID: 2, Role: types.UserRoleTeacher}

	t.Run("task stats: forbidden", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeContest, int64(1), u, types.PermissionEdit).Return(errors.ErrForbidden)
		_, err := s.service.GetTaskStatsForContest(db, u, 1)
		assert.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("task stats: success rate", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeContest, int64(1), u, types.PermissionEdit).Return(nil)
		s.contestService.EXPECT().GetDetailed(db, u, int64(1)).Return(&schemas.ContestDetailed{}, nil)
		s.submissionRepository.EXPECT().GetTaskStatsForContest(db, int64(1)).Return([]models.ContestTaskStatsModel{
			{Task: models.Task{ID: 1}, SubmittedCount: 4, FullySolvedCount: 1},
			{Task: models.Task{ID: 2}, SubmittedCount: 0},
		}, nil)
		stats, err := s.service.GetTaskStatsForContest(db, u, 1)
		require.NoError(t, err)
		require.Len(t, stats, 2)
		assert.InDelta(t, 25.0, stats[0].SuccessRate, 0.001)
		assert.Zero(t, stats[1].SuccessRate, "no division by zero")
	})

	t.Run("task stats: contest lookup error", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeContest, int64(1), u, types.PermissionEdit).Return(nil)
		s.contestService.EXPECT().GetDetailed(db, u, int64(1)).Return(nil, errors.ErrNotFound)
		_, err := s.service.GetTaskStatsForContest(db, u, 1)
		assert.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("user stats for task: task not in contest", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeContest, int64(1), u, types.PermissionEdit).Return(nil)
		s.contestService.EXPECT().IsTaskInContest(db, int64(1), int64(9)).Return(false, nil)
		_, err := s.service.GetUserStatsForContestTask(db, u, 1, 9)
		assert.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("user stats for task: best submission id only when set", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeContest, int64(1), u, types.PermissionEdit).Return(nil)
		s.contestService.EXPECT().IsTaskInContest(db, int64(1), int64(9)).Return(true, nil)
		s.submissionRepository.EXPECT().GetUserStatsForContestTask(db, int64(1), int64(9)).Return([]models.TaskUserStatsModel{
			{User: models.User{ID: 5}, SubmissionCount: 2, BestScore: 50, BestSubmissionID: 77},
			{User: models.User{ID: 6}},
		}, nil)
		stats, err := s.service.GetUserStatsForContestTask(db, u, 1, 9)
		require.NoError(t, err)
		require.Len(t, stats, 2)
		require.NotNil(t, stats[0].BestSubmissionID)
		assert.Equal(t, int64(77), *stats[0].BestSubmissionID)
		assert.Nil(t, stats[1].BestSubmissionID)
	})

	t.Run("user stats for contest: maps breakdown", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		uid := int64(5)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeContest, int64(1), u, types.PermissionEdit).Return(nil)
		s.submissionRepository.EXPECT().GetUserStatsForContest(db, int64(1), &uid).Return([]models.UserContestStatsFull{{
			User: models.User{ID: 5}, TasksAttempted: 2, TasksSolved: 1,
			TaskBreakdown: []models.UserTaskPerformanceModel{{TaskID: 9, TaskTitle: "A", BestScore: 100, AttemptCount: 3, IsSolved: true}},
		}}, nil)
		stats, err := s.service.GetUserStatsForContest(db, u, 1, &uid)
		require.NoError(t, err)
		require.Len(t, stats, 1)
		assert.Equal(t, 2, stats[0].TasksAttempted)
		require.Len(t, stats[0].TaskBreakdown, 1)
		assert.True(t, stats[0].TaskBreakdown[0].IsSolved)
	})

	t.Run("user stats for contest: forbidden", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeContest, int64(1), u, types.PermissionEdit).Return(errors.ErrForbidden)
		_, err := s.service.GetUserStatsForContest(db, u, 1, nil)
		assert.ErrorIs(t, err, errors.ErrForbidden)
	})
}

func TestAuthorizeFilters(t *testing.T) {
	db := &testutils.MockDatabase{}
	teacherUser := &schemas.User{ID: 2, Role: types.UserRoleTeacher}
	contestID, taskID := int64(1), int64(9)
	params := schemas.PaginationParams{Limit: 10}

	t.Run("task not in contest is denied", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeContest, contestID, teacherUser, types.PermissionEdit).Return(nil)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, teacherUser, types.PermissionEdit).Return(nil)
		s.contestService.EXPECT().IsTaskInContest(db, contestID, taskID).Return(false, nil)
		_, err := s.service.GetGroups(db, teacherUser, 5, types.SubmissionGroupByTask, &taskID, &contestID, params)
		assert.ErrorIs(t, err, errors.ErrPermissionDenied)
	})

	t.Run("no task access is denied", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		s.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, teacherUser, types.PermissionEdit).Return(errors.ErrForbidden)
		_, err := s.service.GetGroups(db, teacherUser, 5, types.SubmissionGroupByTask, &taskID, nil, params)
		assert.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("in-contest check error propagates", func(t *testing.T) {
		s := setupSubmissionServiceTest(t)
		boom := stderrors.New("boom")
		s.accessControlService.EXPECT().CanUserAccess(db, gomock.Any(), gomock.Any(), teacherUser, types.PermissionEdit).Return(nil).Times(2)
		s.contestService.EXPECT().IsTaskInContest(db, contestID, taskID).Return(false, boom)
		_, err := s.service.GetGroups(db, teacherUser, 5, types.SubmissionGroupByTask, &taskID, &contestID, params)
		assert.ErrorIs(t, err, boom)
	})
}
