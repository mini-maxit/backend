package service_test

import (
	"encoding/json"
	stderrors "errors"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/mini-maxit/backend/internal/database"
	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	"github.com/mini-maxit/backend/package/filestorage"
	"github.com/mini-maxit/backend/package/repository"
	mock_repository "github.com/mini-maxit/backend/package/repository/mocks"
	"github.com/mini-maxit/backend/package/service"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"
)

const (
	testRoleAdmin             = "admin"
	testRoleTeacher           = "teacher"
	testRoleStudent           = "student"
	testSortBySubmittedAtDesc = "submitted_at:desc"
)

// testSetup holds all mocks and the service for testing
type testSetup struct {
	ctrl                       *gomock.Controller
	accessControlService       *mock_service.MockAccessControlService
	contestService             *mock_service.MockContestService
	fileRepository             *mock_repository.MockFile
	submissionRepository       *mock_repository.MockSubmissionRepository
	submissionResultRepository *mock_repository.MockSubmissionResultRepository
	testCaseRepository         *mock_repository.MockTestCaseRepository
	testResultRepository       *mock_repository.MockTestRepository
	groupRepository            *mock_repository.MockGroupRepository
	taskRepository             *mock_repository.MockTaskRepository
	languageService            *mock_service.MockLanguageService
	taskService                *mock_service.MockTaskService
	userService                *mock_service.MockUserService
	queueService               *mock_service.MockQueueService
	fileStorageService         *filestorage.MockFileStorageService
	service                    service.SubmissionService
}

// setupSubmissionServiceTest initializes all mocks and returns a testSetup struct
func setupSubmissionServiceTest(t *testing.T) *testSetup {
	ctrl := gomock.NewController(t)

	contestService := mock_service.NewMockContestService(ctrl)
	fileRepository := mock_repository.NewMockFile(ctrl)
	submissionRepository := mock_repository.NewMockSubmissionRepository(ctrl)
	submissionResultRepository := mock_repository.NewMockSubmissionResultRepository(ctrl)
	inputOutputRepository := mock_repository.NewMockTestCaseRepository(ctrl)
	testResultRepository := mock_repository.NewMockTestRepository(ctrl)
	groupRepository := mock_repository.NewMockGroupRepository(ctrl)
	taskRepository := mock_repository.NewMockTaskRepository(ctrl)
	languageService := mock_service.NewMockLanguageService(ctrl)
	taskService := mock_service.NewMockTaskService(ctrl)
	userService := mock_service.NewMockUserService(ctrl)
	queueService := mock_service.NewMockQueueService(ctrl)
	acs := mock_service.NewMockAccessControlService(ctrl)
	fsMock := filestorage.NewMockFileStorageService(ctrl)
	// By default allow any GetSignedFileURL call to return a fake signed URL
	fsMock.EXPECT().GetSignedFileURL(gomock.Any(), gomock.Any()).
		Return("http://localhost:8888/buckets/maxit/path?expires=9999999999&signature=fakesig", nil).
		AnyTimes()

	svc := service.NewSubmissionService(
		acs,
		contestService,
		fsMock,
		fileRepository,
		submissionRepository,
		submissionResultRepository,
		inputOutputRepository,
		testResultRepository,
		groupRepository,
		taskRepository,
		languageService,
		taskService,
		userService,
		queueService,
	)

	return &testSetup{
		ctrl:                       ctrl,
		contestService:             contestService,
		fileRepository:             fileRepository,
		submissionRepository:       submissionRepository,
		submissionResultRepository: submissionResultRepository,
		testCaseRepository:         inputOutputRepository,
		testResultRepository:       testResultRepository,
		groupRepository:            groupRepository,
		taskRepository:             taskRepository,
		languageService:            languageService,
		taskService:                taskService,
		userService:                userService,
		queueService:               queueService,
		accessControlService:       acs,
		fileStorageService:         fsMock,
		service:                    svc,
	}
}

func TestCreate(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()

	submission := &models.Submission{
		TaskID: 1,
		UserID: 1,

		Order:      1,
		LanguageID: 1,
		Status:     types.SubmissionStatusReceived,
	}

	t.Run("Succesful", func(t *testing.T) {
		submissionID := rand.Int64()
		expectedModel := &models.Submission{
			TaskID:     rand.Int64(),
			UserID:     rand.Int64(),
			Order:      rand.Int(),
			LanguageID: rand.Int64(),
			ContestID:  nil,
			FileID:     rand.Int64(),
			Status:     types.SubmissionStatusReceived,
		}
		setup.submissionRepository.EXPECT().Create(
			gomock.Any(),
			gomock.AssignableToTypeOf(&models.Submission{}),
		).DoAndReturn(func(_ *gorm.DB, s *models.Submission) (int64, error) {
			if !reflect.DeepEqual(s, expectedModel) {
				t.Fatalf("invalid submission model passed to repo. exp=%v got=%v", expectedModel, s)
			}
			submission.ID = submissionID
			submission.SubmittedAt = time.Now()
			return submission.ID, nil
		}).Times(1)

		id, err := setup.service.Create(nil, expectedModel.TaskID, expectedModel.UserID, expectedModel.LanguageID, expectedModel.ContestID, expectedModel.Order, expectedModel.FileID)
		require.NoError(t, err)
		assert.Equal(t, submissionID, id)
	})

	t.Run("Fails if repository fails unexpectedly", func(t *testing.T) {
		setup.submissionRepository.EXPECT().
			Create(gomock.Any(), gomock.AssignableToTypeOf(&models.Submission{})).
			DoAndReturn(func(_ *gorm.DB, _ *models.Submission) (int64, error) {
				return 0, gorm.ErrInvalidData
			}).
			Times(1)
		contestID := int64(1)
		id, err := setup.service.Create(nil, 1, 1, 1, &contestID, 1, 1)
		require.Error(t, err)
		assert.Equal(t, int64(0), id)
	})
}

func TestCreateSubmissionResult(t *testing.T) {
	submission := &models.Submission{
		ID:          1,
		TaskID:      1,
		UserID:      1,
		Order:       1,
		LanguageID:  1,
		Status:      types.SubmissionStatusReceived,
		SubmittedAt: time.Now(),
	}

	testCases := []struct {
		name          string
		setupMocks    func(*mock_repository.MockSubmissionRepository, *mock_repository.MockSubmissionResultRepository, *mock_repository.MockTestCaseRepository, *mock_repository.MockTestRepository)
		expectedID    int64
		expectedErr   bool
		queueResponse schemas.QueueResponseMessage
	}{
		{
			name: "Could not unmarshal response message payload",
			setupMocks: func(mSubmissionRepo *mock_repository.MockSubmissionRepository, mSubmissionResRepo *mock_repository.MockSubmissionResultRepository, mIORepo *mock_repository.MockTestCaseRepository, mTestRepo *mock_repository.MockTestRepository) {
				// No mocks needed for this test case
			},
			expectedID:    int64(-1),
			expectedErr:   true,
			queueResponse: schemas.QueueResponseMessage{},
		},
		{
			name: "Late failure does not replace a result",
			setupMocks: func(_ *mock_repository.MockSubmissionRepository, mSubmissionResRepo *mock_repository.MockSubmissionResultRepository, _ *mock_repository.MockTestCaseRepository, _ *mock_repository.MockTestRepository) {
				mSubmissionResRepo.EXPECT().GetBySubmission(gomock.Any(), int64(1)).Return(
					&models.SubmissionResult{ID: 4, SubmissionID: 1, Code: types.SubmissionResultCodeSuccess}, nil)
			},
			expectedID:    4,
			queueResponse: schemas.QueueResponseMessage{Payload: json.RawMessage(`{"status_code":5,"message":"task failed too many times"}`)},
		},
		{
			name: "Could not put test result",
			setupMocks: func(mSubmissionRepo *mock_repository.MockSubmissionRepository, mSubmissionResRepo *mock_repository.MockSubmissionResultRepository, mIORepo *mock_repository.MockTestCaseRepository, mTestRepo *mock_repository.MockTestRepository) {
				submissionResult := &models.SubmissionResult{ID: int64(1), SubmissionID: int64(1)}
				test1 := &models.TestResult{}
				mSubmissionResRepo.EXPECT().GetBySubmission(gomock.Any(), int64(1)).Return(submissionResult, nil).Times(1)
				mSubmissionResRepo.EXPECT().Put(gomock.Any(), gomock.Any()).Return(nil).Times(1)
				mTestRepo.EXPECT().GetBySubmissionAndOrder(gomock.Any(), int64(1), 1).Return(test1, nil).Times(1)
				mTestRepo.EXPECT().Put(gomock.Any(), gomock.Any()).Return(gorm.ErrInvalidData).Times(1)
			},
			expectedID:  int64(-1),
			expectedErr: true,
			queueResponse: schemas.QueueResponseMessage{Payload: json.RawMessage(`
				{
				"status_code":1,
				"message":"solution executed successfully",
				"test_results":
				[
					{"passed":false,"status_code": 1, "error_message":"difference at line 1:\noutput:   hello, world!\nexpected: hello world!\n\n",
					"order":1},
					{"passed":true,"status_code": 0, "error_message":"","order":2}
				]
				}
			`)},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			setup := setupSubmissionServiceTest(t)
			defer setup.ctrl.Finish()

			tc.setupMocks(setup.submissionRepository, setup.submissionResultRepository, setup.testCaseRepository, setup.testResultRepository)
			id, err := setup.service.CreateSubmissionResult(nil, submission.ID, tc.queueResponse)
			if tc.expectedErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedID, id)
		})
	}
}

func TestGetAvailableLanguages(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()

	t.Run("Success", func(t *testing.T) {
		expectedLanguages := []schemas.LanguageConfig{
			{Type: "Python", Version: "3.8"},
			{Type: "Python", Version: testPythonVersion39},
			{Type: "Go", Version: "1.22"},
			{Type: "Go", Version: "1.23"},
		}

		setup.languageService.EXPECT().GetAllEnabled(gomock.Any()).Return(expectedLanguages, nil).Times(1)

		languages, err := setup.service.GetAvailableLanguages(nil)

		require.NoError(t, err)
		assert.Equal(t, expectedLanguages, languages)
	})

	t.Run("Error fetching languages", func(t *testing.T) {
		setup.languageService.EXPECT().GetAllEnabled(gomock.Any()).Return(nil, gorm.ErrRecordNotFound).Times(1)

		languages, err := setup.service.GetAvailableLanguages(nil)

		require.Error(t, err)
		assert.Nil(t, languages)
	})
}
func TestGetAll(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()
	testCases := []struct {
		name           string
		user           *schemas.User
		userID         *int64
		expectedMethod func() *gomock.Call
		expectedResult *schemas.PaginatedResult[[]schemas.Submission]
		expectedErr    bool
	}{
		{
			name:   "Admin retrieves all submissions",
			user:   &schemas.User{Role: testRoleAdmin},
			userID: nil,
			expectedMethod: func() *gomock.Call {
				return setup.submissionRepository.EXPECT().GetAll(gomock.Any(), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return([]models.Submission{
					{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
					{ID: 2, TaskID: 2, UserID: 2, Status: types.SubmissionStatusEvaluated},
				}, int64(2), nil).Times(1)
			},
			expectedResult: &schemas.PaginatedResult[[]schemas.Submission]{
				Pagination: schemas.PaginationMetadata{
					CurrentPage: 1,
					PageSize:    10,
					TotalItems:  2,
					TotalPages:  1,
				},
				Items: []schemas.Submission{
					{ID: 1, Status: types.SubmissionStatusReceived},
					{ID: 2, Status: types.SubmissionStatusEvaluated},
				},
			},
			expectedErr: false,
		},
		{
			name:   "Teacher retrieves submissions for their tasks",
			user:   &schemas.User{Role: testRoleTeacher, ID: 1},
			userID: nil,
			expectedMethod: func() *gomock.Call {
				return setup.submissionRepository.EXPECT().GetAllForTeacher(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
					[]models.Submission{
						{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
						{ID: 2, TaskID: 2, UserID: 2, Status: types.SubmissionStatusEvaluated},
					}, int64(2), nil).Times(1)
			},
			expectedResult: &schemas.PaginatedResult[[]schemas.Submission]{
				Pagination: schemas.PaginationMetadata{
					CurrentPage: 1,
					PageSize:    10,
					TotalItems:  2,
					TotalPages:  1,
				},
				Items: []schemas.Submission{
					{ID: 1, Status: types.SubmissionStatusReceived},
					{ID: 2, Status: types.SubmissionStatusEvaluated},
				},
			},
			expectedErr: false,
		},
		{
			name:   "Student retrieves their own submissions",
			user:   &schemas.User{Role: testRoleStudent, ID: 1},
			userID: nil,
			expectedMethod: func() *gomock.Call {
				return setup.submissionRepository.EXPECT().GetAllByUser(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
					[]models.Submission{
						{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
					}, int64(1), nil).Times(1)
			},
			expectedResult: &schemas.PaginatedResult[[]schemas.Submission]{
				Pagination: schemas.PaginationMetadata{
					CurrentPage: 1,
					PageSize:    10,
					TotalItems:  1,
					TotalPages:  1,
				},
				Items: []schemas.Submission{
					{ID: 1, Status: types.SubmissionStatusReceived},
				},
			},
			expectedErr: false,
		},
		{
			name:   "Error retrieving submissions",
			user:   &schemas.User{Role: testRoleAdmin},
			userID: nil,
			expectedMethod: func() *gomock.Call {
				return setup.submissionRepository.EXPECT().GetAll(gomock.Any(), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
					nil, int64(0), gorm.ErrInvalidData,
				).Times(1)
			},
			expectedResult: nil,
			expectedErr:    true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tc.expectedMethod()
			paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: ""}

			submissions, err := setup.service.GetAll(nil, tc.user, tc.userID, nil, nil, paginationParams)

			if tc.expectedErr {
				require.Error(t, err)
				assert.Nil(t, submissions)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.expectedResult, submissions)
			}
		})
	}
}

func TestGetAllSignedURLs(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()

	setup.submissionRepository.EXPECT().GetAll(gomock.Any(), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return([]models.Submission{
		{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived, File: models.File{Path: "tasks/1/submissions/1/solution.py"}},
		{ID: 2, TaskID: 2, UserID: 2, Status: types.SubmissionStatusEvaluated},
	}, int64(2), nil).Times(1)

	paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: ""}
	result, err := setup.service.GetAll(nil, &schemas.User{Role: testRoleAdmin}, nil, nil, nil, paginationParams)

	require.NoError(t, err)
	require.NotNil(t, result)

	for _, s := range result.Items {
		if s.FileURL != "" {
			assert.Contains(t, s.FileURL, "expires=", "list file URL must be signed")
			assert.Contains(t, s.FileURL, "signature=", "list file URL must be signed")
		}
	}
}

func TestGetSignedTestResultURLs(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()

	stdout := models.File{Path: "solution/1/1/1/stdout/1.out", Bucket: testBucket}
	stderr := models.File{Path: "solution/1/1/1/stderr/1.err", Bucket: testBucket}
	diff := models.File{Path: "solution/1/1/1/diff/1.diff", Bucket: testBucket}

	submission := &models.Submission{
		ID:     1,
		TaskID: 1,
		UserID: 1,
		Status: types.SubmissionStatusEvaluated,
		File:   models.File{Path: "solution/1/1/1/solution.py"},
		Result: &models.SubmissionResult{
			ID: 1, SubmissionID: 1,
			TestResults: []models.TestResult{
				{
					ID: 1, SubmissionResultID: 1, TestCaseID: 1,
					StatusCode: types.TestResultStatusCodeOK,
					StdoutFile: stdout,
					StderrFile: stderr,
					DiffFile:   diff,
				},
			},
		},
	}

	setup.submissionRepository.EXPECT().Get(gomock.Any(), int64(1)).Return(submission, nil).Times(1)

	result, err := setup.service.Get(nil, 1, &schemas.User{Role: testRoleAdmin})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.Result)
	require.Len(t, result.Result.TestResults, 1)

	tr := result.Result.TestResults[0]
	for name, url := range map[string]string{
		"stdout": tr.StdoutURL,
		"stderr": tr.StderrURL,
		"diff":   tr.DiffURL,
	} {
		assert.NotEmpty(t, url, "%s URL must be set", name)
		assert.Contains(t, url, "expires=", "%s URL must be signed", name)
		assert.Contains(t, url, "signature=", "%s URL must be signed", name)
	}
}

func TestDiffURLIsHiddenFromStudents(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()

	submission := models.Submission{
		ID: 1, TaskID: 1, UserID: 1,
		Result: &models.SubmissionResult{TestResults: []models.TestResult{{
			StatusCode: types.TestResultStatusCodeOK,
			StdoutFile: models.File{Path: "solution/1/1/1/stdout/1.out"},
			StderrFile: models.File{Path: "solution/1/1/1/stderr/1.err"},
			DiffFile:   models.File{Path: "solution/1/1/1/diff/1.diff"},
		}}},
	}
	list := []models.Submission{submission}
	setup.submissionRepository.EXPECT().Get(gomock.Any(), int64(1)).Return(&submission, nil).AnyTimes()
	setup.submissionRepository.EXPECT().GetAllByUser(gomock.Any(), int64(1), gomock.Any()).Return(list, int64(1), nil).AnyTimes()
	setup.submissionRepository.EXPECT().GetAllForTaskByUser(gomock.Any(), int64(1), int64(1), gomock.Any()).Return(list, int64(1), nil).AnyTimes()
	setup.submissionRepository.EXPECT().GetAllForTeacher(gomock.Any(), int64(2), gomock.Any()).Return(list, int64(1), nil).AnyTimes()
	setup.userService.EXPECT().IsTaskAssignedToUser(gomock.Any(), int64(1), int64(1)).Return(true, nil).AnyTimes()

	student := &schemas.User{ID: 1, Role: types.UserRoleStudent}
	teacher := &schemas.User{ID: 2, Role: types.UserRoleTeacher}
	page := schemas.PaginationParams{Limit: 10}

	detailed, err := setup.service.Get(nil, 1, student)
	require.NoError(t, err)
	all, err := setup.service.GetAll(nil, student, nil, nil, nil, page)
	require.NoError(t, err)
	forUser, err := setup.service.GetAllForUser(nil, 1, student, page)
	require.NoError(t, err)
	forTask, err := setup.service.GetAllForTask(nil, 1, student, page)
	require.NoError(t, err)

	for name, s := range map[string]schemas.Submission{
		"Get":           detailed.Submission,
		"GetAll":        all.Items[0],
		"GetAllForUser": forUser.Items[0],
		"GetAllForTask": forTask.Items[0],
	} {
		tr := s.Result.TestResults[0]
		assert.Empty(t, tr.DiffURL, "%s must not give students the diff", name)
		assert.NotEmpty(t, tr.StdoutURL, "%s must still give students their output", name)
		assert.NotEmpty(t, tr.StderrURL, "%s must still give students their errors", name)
	}

	forTeacher, err := setup.service.GetAll(nil, teacher, nil, nil, nil, page)
	require.NoError(t, err)
	assert.NotEmpty(t, forTeacher.Items[0].Result.TestResults[0].DiffURL)
}

func TestGet(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()

	testCases := []struct {
		name               string
		user               *schemas.User
		expectedSubmission *models.Submission
		expectedErr        bool
	}{
		{
			name:               "Admin retrieves a submission",
			user:               &schemas.User{Role: testRoleAdmin},
			expectedSubmission: &models.Submission{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
			expectedErr:        false,
		},
		{
			name:               "Student tries to access another user's submission",
			user:               &schemas.User{Role: testRoleStudent, ID: 1},
			expectedSubmission: &models.Submission{ID: 1, TaskID: 1, UserID: 2, Status: types.SubmissionStatusReceived},
			expectedErr:        true,
		},
		{
			name: "Teacher tries to access a submission for a task they didn't create",
			user: &schemas.User{Role: testRoleTeacher, ID: 2},
			expectedSubmission: &models.Submission{
				ID:     1,
				TaskID: 1,
				UserID: 2,
				Task:   models.Task{CreatedBy: 3},
			},
			expectedErr: true,
		},
		{
			name: "Teacher retrieves a submission for a task they created",
			user: &schemas.User{Role: testRoleTeacher, ID: 2},
			expectedSubmission: &models.Submission{
				ID:     1,
				TaskID: 1,
				UserID: 2,
				Task:   models.Task{CreatedBy: 2},
			},
			expectedErr: false,
		},
		{
			name:               "Error retrieving submission",
			user:               &schemas.User{Role: testRoleAdmin},
			expectedSubmission: nil,
			expectedErr:        true,
		},
		{
			name: "Teacher has contest manage permission",
			user: &schemas.User{Role: testRoleTeacher, ID: 2},
			expectedSubmission: &models.Submission{
				ID:        1,
				TaskID:    1,
				UserID:    2,
				Task:      models.Task{CreatedBy: 3},
				ContestID: func() *int64 { v := int64(10); return &v }(),
			},
			expectedErr: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.expectedSubmission != nil {
				setup.submissionRepository.EXPECT().Get(gomock.Any(), int64(1)).Return(tc.expectedSubmission, nil).Times(1)
			} else {
				setup.submissionRepository.EXPECT().Get(gomock.Any(), int64(1)).Return(nil, gorm.ErrRecordNotFound).Times(1)
			}

			// Expect access control checks for teacher role
			if tc.user.Role == testRoleTeacher && tc.expectedSubmission != nil {
				// If this is the contest path (task check fails, contest check passes)
				if tc.expectedSubmission.ContestID != nil && !tc.expectedErr && tc.name == "Teacher has contest manage permission" {
					setup.accessControlService.EXPECT().
						CanUserAccess(gomock.Any(), types.ResourceTypeContest, *tc.expectedSubmission.ContestID, tc.user, types.PermissionManage).
						Return(nil).
						Times(1)
				} else {
					if tc.expectedErr {
						setup.accessControlService.EXPECT().
							CanUserAccess(gomock.Any(), types.ResourceTypeTask, tc.expectedSubmission.TaskID, tc.user, types.PermissionManage).
							Return(assert.AnError).
							Times(1)
					} else {
						setup.accessControlService.EXPECT().
							CanUserAccess(gomock.Any(), types.ResourceTypeTask, tc.expectedSubmission.TaskID, tc.user, types.PermissionManage).
							Return(nil).
							Times(1)
					}
				}
			}

			submission, err := setup.service.Get(nil, 1, tc.user)

			if tc.expectedErr {
				require.Error(t, err)
				assert.Nil(t, submission)
			} else {
				require.NoError(t, err)
				assert.Equal(t, int64(1), submission.ID)
			}
		})
	}

	t.Run("file URL is signed", func(t *testing.T) {
		filePath := "tasks/1/users/1/submissions/1/solution.py"
		expectedSubmission := &models.Submission{
			ID:     1,
			TaskID: 1,
			UserID: 1,
			Status: types.SubmissionStatusReceived,
			File:   models.File{Path: filePath},
		}

		setup.submissionRepository.EXPECT().
			Get(gomock.Any(), int64(1)).
			Return(expectedSubmission, nil).
			Times(1)

		user := &schemas.User{Role: testRoleAdmin}
		result, err := setup.service.Get(nil, 1, user)

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Contains(t, result.FileURL, "expires=", "file URL must be signed")
		assert.Contains(t, result.FileURL, "signature=", "file URL must be signed")
		assert.Contains(t, result.Submission.FileURL, "expires=", "embedded file URL must also be signed")
		assert.Contains(t, result.Submission.FileURL, "signature=", "embedded file URL must also be signed")
	})
}

func TestSubmissionGetAllForUser(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()

	t.Run("Admin retrieves all submissions for a user", func(t *testing.T) {
		expectedSubmissions := []models.Submission{
			{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
			{ID: 2, TaskID: 2, UserID: 1, Status: types.SubmissionStatusEvaluated},
		}

		setup.submissionRepository.EXPECT().GetAllByUser(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			expectedSubmissions, int64(len(expectedSubmissions)), nil,
		).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleAdmin}

		submissions, err := setup.service.GetAllForUser(nil, 1, user, paginationParams)

		require.NoError(t, err)
		assert.Len(t, submissions.Items, 2)
	})

	t.Run("Student retrieves their own submissions", func(t *testing.T) {
		expectedSubmissions := []models.Submission{
			{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
		}

		setup.submissionRepository.EXPECT().GetAllByUser(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			expectedSubmissions, int64(len(expectedSubmissions)), nil,
		).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleStudent, ID: 1}

		submissions, err := setup.service.GetAllForUser(nil, 1, user, paginationParams)

		require.NoError(t, err)
		assert.Len(t, submissions.Items, 1)
	})

	t.Run("Student tries to retrieve another user's submissions", func(t *testing.T) {
		user := &schemas.User{Role: testRoleStudent, ID: 2}
		expectedSubmissions := []models.Submission{
			{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
		}
		setup.submissionRepository.EXPECT().GetAllByUser(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			expectedSubmissions, int64(len(expectedSubmissions)), nil,
		).Times(1)
		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}

		submissions, err := setup.service.GetAllForUser(nil, 1, user, paginationParams)

		require.Error(t, err)
		assert.Nil(t, submissions)
	})

	t.Run("Teacher retrieves submissions for their tasks", func(t *testing.T) {
		expectedSubmissions := []models.Submission{
			{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
			{ID: 2, TaskID: 2, UserID: 1, Status: types.SubmissionStatusEvaluated},
		}

		setup.submissionRepository.EXPECT().GetAllByUser(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			expectedSubmissions, int64(len(expectedSubmissions)), nil,
		).Times(1)
		setup.accessControlService.EXPECT().CanUserAccess(gomock.Any(), types.ResourceTypeTask, gomock.Any(), gomock.Any(), types.PermissionEdit).Return(nil).Times(2)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleTeacher, ID: 2}

		submissions, err := setup.service.GetAllForUser(nil, 1, user, paginationParams)

		require.NoError(t, err)
		assert.Len(t, submissions.Items, 2)
	})

	t.Run("Teacher only sees submissions for tasks they have access to", func(t *testing.T) {
		expectedSubmissions := []models.Submission{
			{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
			{ID: 2, TaskID: 2, UserID: 1, Status: types.SubmissionStatusReceived},
			{ID: 3, TaskID: 3, UserID: 1, Status: types.SubmissionStatusReceived},
		}

		setup.submissionRepository.EXPECT().GetAllByUser(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			expectedSubmissions, int64(len(expectedSubmissions)), nil,
		).Times(1)
		// Adjacent rows without access: the old in-loop slices.Delete skipped the second one.
		setup.accessControlService.EXPECT().CanUserAccess(gomock.Any(), types.ResourceTypeTask, int64(1), gomock.Any(), types.PermissionEdit).Return(errors.ErrForbidden).Times(1)
		setup.accessControlService.EXPECT().CanUserAccess(gomock.Any(), types.ResourceTypeTask, int64(2), gomock.Any(), types.PermissionEdit).Return(errors.ErrForbidden).Times(1)
		setup.accessControlService.EXPECT().CanUserAccess(gomock.Any(), types.ResourceTypeTask, int64(3), gomock.Any(), types.PermissionEdit).Return(nil).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleTeacher, ID: 2}

		submissions, err := setup.service.GetAllForUser(nil, 1, user, paginationParams)

		require.NoError(t, err)
		require.Len(t, submissions.Items, 1)
		assert.Equal(t, int64(3), submissions.Items[0].ID)
	})

	t.Run("Error retrieving submissions", func(t *testing.T) {
		setup.submissionRepository.EXPECT().GetAllByUser(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			nil, int64(0), gorm.ErrInvalidData,
		).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleAdmin}

		submissions, err := setup.service.GetAllForUser(nil, 1, user, paginationParams)

		require.Error(t, err)
		assert.Nil(t, submissions)
	})
}

func TestGetAllForTask(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()

	t.Run("Admin retrieves all submissions for a task", func(t *testing.T) {
		expectedSubmissions := []models.Submission{
			{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
			{ID: 2, TaskID: 1, UserID: 2, Status: types.SubmissionStatusEvaluated},
		}

		setup.submissionRepository.EXPECT().GetAllForTask(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			expectedSubmissions, int64(len(expectedSubmissions)), nil,
		).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleAdmin}

		submissions, err := setup.service.GetAllForTask(nil, 1, user, paginationParams)

		require.NoError(t, err)
		assert.Len(t, submissions.Items, 2)
	})

	t.Run("Teacher retrieves submissions for their task", func(t *testing.T) {
		expectedTask := &schemas.TaskDetailed{ID: 1}
		expectedSubmissions := []models.Submission{
			{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
			{ID: 2, TaskID: 1, UserID: 2, Status: types.SubmissionStatusEvaluated},
		}

		setup.taskService.EXPECT().Get(gomock.Any(), gomock.Any(), int64(1)).Return(expectedTask, nil).Times(1)
		setup.accessControlService.EXPECT().CanUserAccess(gomock.Any(), types.ResourceTypeTask, int64(1), gomock.Any(), types.PermissionEdit).Return(nil).Times(1)
		setup.submissionRepository.EXPECT().GetAllForTask(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			expectedSubmissions, int64(len(expectedSubmissions)), nil,
		).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleTeacher, ID: 2}

		submissions, err := setup.service.GetAllForTask(nil, 1, user, paginationParams)

		require.NoError(t, err)
		assert.Len(t, submissions.Items, 2)
	})

	t.Run("Teacher tries to retrieve submissions for a task they have no access to", func(t *testing.T) {
		expectedTask := &schemas.TaskDetailed{ID: 1}
		setup.taskService.EXPECT().Get(gomock.Any(), gomock.Any(), int64(1)).Return(expectedTask, nil).Times(1)
		setup.accessControlService.EXPECT().CanUserAccess(gomock.Any(), types.ResourceTypeTask, int64(1), gomock.Any(), types.PermissionEdit).Return(errors.ErrForbidden).Times(1)
		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleTeacher, ID: 3}

		submissions, err := setup.service.GetAllForTask(nil, 1, user, paginationParams)

		require.Error(t, err)
		assert.Nil(t, submissions)
	})
	t.Run("Teacher tries to retrieve submissions for a task, but task get fails", func(t *testing.T) {
		setup.taskService.EXPECT().Get(gomock.Any(), gomock.Any(), int64(1)).Return(nil, gorm.ErrRecordNotFound).Times(1)
		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleTeacher, ID: 3}

		submissions, err := setup.service.GetAllForTask(nil, 1, user, paginationParams)

		require.Error(t, err)
		assert.Nil(t, submissions)
	})

	t.Run("Student retrieves submissions for a task they are assigned to", func(t *testing.T) {
		expectedSubmissions := []models.Submission{
			{ID: 1, TaskID: 1, UserID: 1, Status: types.SubmissionStatusReceived},
		}

		setup.userService.EXPECT().IsTaskAssignedToUser(gomock.Any(), int64(1), int64(1)).Return(true, nil).Times(1)
		setup.submissionRepository.EXPECT().GetAllForTaskByUser(gomock.Any(), int64(1), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			expectedSubmissions, int64(len(expectedSubmissions)), nil,
		).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleStudent, ID: 1}

		submissions, err := setup.service.GetAllForTask(nil, 1, user, paginationParams)

		require.NoError(t, err)
		assert.Len(t, submissions.Items, 1)
	})

	t.Run("Student retrieves submissions for a task, but can't check if he is assigned", func(t *testing.T) {
		setup.userService.EXPECT().IsTaskAssignedToUser(gomock.Any(), int64(1), int64(1)).Return(false, gorm.ErrRecordNotFound).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleStudent, ID: 1}

		submissions, err := setup.service.GetAllForTask(nil, 1, user, paginationParams)

		require.Error(t, err)
		assert.Nil(t, submissions)
	})
	t.Run("Student tries to retrieve submissions for a task they are not assigned to", func(t *testing.T) {
		setup.userService.EXPECT().IsTaskAssignedToUser(gomock.Any(), int64(1), int64(1)).Return(false, nil).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleStudent, ID: 1}

		submissions, err := setup.service.GetAllForTask(nil, 1, user, paginationParams)

		require.Error(t, err)
		assert.Nil(t, submissions)
	})

	t.Run("Error retrieving submissions for a task", func(t *testing.T) {
		setup.submissionRepository.EXPECT().GetAllForTask(gomock.Any(), int64(1), schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).Return(
			nil, int64(0), gorm.ErrInvalidData,
		).Times(1)

		paginationParams := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}
		user := &schemas.User{Role: testRoleAdmin}

		submissions, err := setup.service.GetAllForTask(nil, 1, user, paginationParams)

		require.Error(t, err)
		assert.Nil(t, submissions)
	})
}
func TestMarkSubmissionStatus(t *testing.T) {
	setup := setupSubmissionServiceTest(t)
	defer setup.ctrl.Finish()

	testCases := []struct {
		name          string
		method        func(s service.SubmissionService, db database.Database, id int64, args ...interface{}) error
		expectedCall  func()
		expectedError bool
	}{
		{
			name: "Successfully mark submission as failed",
			method: func(s service.SubmissionService, db database.Database, id int64, args ...interface{}) error {
				return s.MarkFailed(db, id, args[0].(string))
			},
			expectedCall: func() {
				setup.submissionRepository.EXPECT().MarkFailed(gomock.Any(), int64(1), "Error message").Return(nil).Times(1)
			},
			expectedError: false,
		},
		{
			name: "Error marking submission as failed",
			method: func(s service.SubmissionService, db database.Database, id int64, args ...interface{}) error {
				return s.MarkFailed(db, id, args[0].(string))
			},
			expectedCall: func() {
				setup.submissionRepository.EXPECT().MarkFailed(gomock.Any(), int64(1), "Error message").Return(gorm.ErrInvalidData).Times(1)
			},
			expectedError: true,
		},
		{
			name: "Successfully mark submission as complete",
			method: func(s service.SubmissionService, db database.Database, id int64, _ ...interface{}) error {
				return s.MarkComplete(db, id)
			},
			expectedCall: func() {
				setup.submissionRepository.EXPECT().MarkEvaluated(gomock.Any(), int64(1)).Return(nil).Times(1)
			},
			expectedError: false,
		},
		{
			name: "Error marking submission as complete",
			method: func(s service.SubmissionService, db database.Database, id int64, _ ...interface{}) error {
				return s.MarkComplete(db, id)
			},
			expectedCall: func() {
				setup.submissionRepository.EXPECT().MarkEvaluated(gomock.Any(), int64(1)).Return(gorm.ErrInvalidData).Times(1)
			},
			expectedError: true,
		},
		{
			name: "Successfully mark submission as processing",
			method: func(s service.SubmissionService, db database.Database, id int64, _ ...interface{}) error {
				return s.MarkProcessing(db, id)
			},
			expectedCall: func() {
				setup.submissionRepository.EXPECT().MarkProcessing(gomock.Any(), int64(1)).Return(nil).Times(1)
			},
			expectedError: false,
		},
		{
			name: "Error marking submission as processing",
			method: func(s service.SubmissionService, db database.Database, id int64, _ ...interface{}) error {
				return s.MarkProcessing(db, id)
			},
			expectedCall: func() {
				setup.submissionRepository.EXPECT().MarkProcessing(gomock.Any(), int64(1)).Return(gorm.ErrInvalidData).Times(1)
			},
			expectedError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tc.expectedCall()
			var err error
			if tc.name == "Successfully mark submission as failed" || tc.name == "Error marking submission as failed" {
				err = tc.method(setup.service, nil, 1, "Error message")
			} else {
				err = tc.method(setup.service, nil, 1)
			}
			if tc.expectedError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSubmitAccess(t *testing.T) {
	db := &testutils.MockDatabase{}
	taskID := int64(7)
	student := &schemas.User{ID: 3, Role: types.UserRoleStudent}
	teacher := &schemas.User{ID: 4, Role: types.UserRoleTeacher}
	// returned by the first call after the access checks, to stop Submit there
	errPastAccess := stderrors.New("past access checks")

	t.Run("student without contestId is forbidden", func(t *testing.T) {
		setup := setupSubmissionServiceTest(t)
		setup.taskService.EXPECT().Get(db, student, taskID).Return(&schemas.TaskDetailed{ID: taskID}, nil)
		setup.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, student, types.PermissionEdit).Return(errors.ErrForbidden)

		_, err := setup.service.Submit(db, student, taskID, 1, nil, "solution.c")
		require.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("task collaborator without contestId passes access checks", func(t *testing.T) {
		setup := setupSubmissionServiceTest(t)
		setup.taskService.EXPECT().Get(db, teacher, taskID).Return(&schemas.TaskDetailed{ID: taskID}, nil)
		setup.accessControlService.EXPECT().CanUserAccess(db, types.ResourceTypeTask, taskID, teacher, types.PermissionEdit).Return(nil)
		setup.submissionRepository.EXPECT().GetLatestForTaskByUser(db, taskID, teacher.ID).Return(nil, errPastAccess)

		_, err := setup.service.Submit(db, teacher, taskID, 1, nil, "solution.c")
		require.ErrorIs(t, err, errPastAccess)
	})

	t.Run("participant with contestId passes access checks", func(t *testing.T) {
		setup := setupSubmissionServiceTest(t)
		contestID := int64(5)
		setup.taskService.EXPECT().Get(db, student, taskID).Return(&schemas.TaskDetailed{ID: taskID}, nil)
		setup.contestService.EXPECT().ValidateContestSubmission(db, contestID, taskID, student.ID).Return(nil)
		setup.submissionRepository.EXPECT().GetLatestForTaskByUser(db, taskID, student.ID).Return(nil, errPastAccess)

		_, err := setup.service.Submit(db, student, taskID, 1, &contestID, "solution.c")
		require.ErrorIs(t, err, errPastAccess)
	})
}

func TestGetGroups(t *testing.T) {
	lastAt := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	params := schemas.PaginationParams{Limit: 10, Offset: 0}

	t.Run("Admin groups any user's submissions by task without teacher scope", func(t *testing.T) {
		setup := setupSubmissionServiceTest(t)
		defer setup.ctrl.Finish()
		setup.submissionRepository.EXPECT().
			GetTaskGroupsByUser(gomock.Any(), int64(7), nil, nil, nil, 10, 0).
			Return([]repository.SubmissionTaskGroup{{TaskID: 3, TaskTitle: "Two Sum", Count: 4, LastSubmittedAt: lastAt}}, int64(12), nil)

		result, err := setup.service.GetGroups(nil, &schemas.User{ID: 1, Role: testRoleAdmin}, 7, types.SubmissionGroupByTask, nil, nil, params)
		require.NoError(t, err)
		assert.Equal(t, []schemas.SubmissionGroup{{Key: "3", Label: "Two Sum", Count: 4, LastSubmittedAt: lastAt}}, result.Items)
		assert.Equal(t, 12, result.Pagination.TotalItems)
	})

	t.Run("Teacher viewing another user is scoped to their own tasks and contests", func(t *testing.T) {
		setup := setupSubmissionServiceTest(t)
		defer setup.ctrl.Finish()
		teacherID := int64(5)
		setup.submissionRepository.EXPECT().
			GetTaskGroupsByUser(gomock.Any(), int64(7), nil, nil, &teacherID, 10, 0).
			Return([]repository.SubmissionTaskGroup{}, int64(0), nil)

		_, err := setup.service.GetGroups(nil, &schemas.User{ID: teacherID, Role: testRoleTeacher}, 7, types.SubmissionGroupByTask, nil, nil, params)
		require.NoError(t, err)
	})

	t.Run("Student cannot group another user's submissions", func(t *testing.T) {
		setup := setupSubmissionServiceTest(t)
		defer setup.ctrl.Finish()

		_, err := setup.service.GetGroups(nil, &schemas.User{ID: 1, Role: testRoleStudent}, 7, types.SubmissionGroupByTask, nil, nil, params)
		require.ErrorIs(t, err, errors.ErrPermissionDenied)
	})

	t.Run("Unknown groupBy is rejected", func(t *testing.T) {
		setup := setupSubmissionServiceTest(t)
		defer setup.ctrl.Finish()

		_, err := setup.service.GetGroups(nil, &schemas.User{ID: 1, Role: testRoleAdmin}, 7, "language", nil, nil, params)
		require.ErrorIs(t, err, errors.ErrInvalidData)
	})
}

func TestGetAllFiltered(t *testing.T) {
	params := schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}

	t.Run("Teacher viewing another user is scoped by TeacherID", func(t *testing.T) {
		setup := setupSubmissionServiceTest(t)
		defer setup.ctrl.Finish()
		teacher := &schemas.User{ID: 5, Role: testRoleTeacher}
		userID, taskID := int64(7), int64(3)
		setup.accessControlService.EXPECT().
			CanUserAccess(gomock.Any(), types.ResourceTypeTask, taskID, teacher, types.PermissionEdit).Return(nil)
		setup.submissionRepository.EXPECT().
			GetAllByUserFiltered(gomock.Any(), userID, repository.SubmissionFilter{TaskID: &taskID, TeacherID: &teacher.ID}, schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).
			Return([]models.Submission{}, int64(0), nil)

		_, err := setup.service.GetAll(nil, teacher, &userID, &taskID, nil, params)
		require.NoError(t, err)
	})

	t.Run("Admin viewing another user is not scoped", func(t *testing.T) {
		setup := setupSubmissionServiceTest(t)
		defer setup.ctrl.Finish()
		admin := &schemas.User{ID: 1, Role: testRoleAdmin}
		userID, contestID := int64(7), int64(4)
		setup.accessControlService.EXPECT().
			CanUserAccess(gomock.Any(), types.ResourceTypeContest, contestID, admin, types.PermissionEdit).Return(nil)
		setup.submissionRepository.EXPECT().
			GetAllByUserFiltered(gomock.Any(), userID, repository.SubmissionFilter{ContestID: &contestID}, schemas.PaginationParams{Limit: 10, Offset: 0, Sort: testSortBySubmittedAtDesc}).
			Return([]models.Submission{}, int64(0), nil)

		_, err := setup.service.GetAll(nil, admin, &userID, nil, &contestID, params)
		require.NoError(t, err)
	})
}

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
