package routes_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/mini-maxit/backend/internal/api/http/httputils"
	"github.com/mini-maxit/backend/internal/api/http/routes"
	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// ContestMatcher is a custom matcher for schemas.CreateContest.
type ContestMatcher struct {
	Expected *schemas.CreateContest
}

func (cm *ContestMatcher) Matches(x interface{}) bool {
	contest, ok := x.(*schemas.CreateContest)
	if !ok {
		return false
	}
	return contest.Name == cm.Expected.Name
}

func (cm *ContestMatcher) String() string {
	return "matches expected schemas.CreateContest"
}

func TestGetContest(t *testing.T) {
	ctrl := gomock.NewController(t)
	cs := mock_service.NewMockContestService(ctrl)
	ss := mock_service.NewMockSubmissionService(ctrl)
	route := routes.NewContestRoute(cs, ss)
	db := &testutils.MockDatabase{}

	mux := mux.NewRouter()

	mux.HandleFunc("/{id}", func(w http.ResponseWriter, r *http.Request) {
		route.GetContest(w, r)
	})

	handler := httputils.MockDatabaseMiddleware(mux, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mockUser := schemas.User{
			ID:    1,
			Role:  testAdmin,
			Email: testExampleMail,
		}
		ctx := context.WithValue(r.Context(), httputils.UserKey, mockUser)
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()

	t.Run("Accept only GET", func(t *testing.T) {
		methods := []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
			req, err := http.NewRequest(method, server.URL+"/1", nil)
			if err != nil {
				t.Fatalf("Failed to create request: %v", err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("Failed to make request: %v", err)
			}
			defer resp.Body.Close()

			assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
		}
	})

	t.Run("Contest not found", func(t *testing.T) {
		cs.EXPECT().GetDetailed(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errors.ErrNotFound)

		resp, err := http.Get(server.URL + "/1")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})

	t.Run("Not authorized", func(t *testing.T) {
		cs.EXPECT().GetDetailed(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errors.ErrForbidden)

		resp, err := http.Get(server.URL + "/1")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	})

	t.Run("Success", func(t *testing.T) {
		contest := &schemas.ContestDetailed{
			BaseContest: schemas.BaseContest{
				ID:          1,
				Name:        "Test Contest",
				Description: "Test Description",
				CreatedBy:   1,
			},
		}

		cs.EXPECT().GetDetailed(gomock.Any(), gomock.Any(), gomock.Any()).Return(contest, nil)

		resp, err := http.Get(server.URL + "/1")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

func TestGetMyContestResults(t *testing.T) {
	ctrl := gomock.NewController(t)
	cs := mock_service.NewMockContestService(ctrl)
	ss := mock_service.NewMockSubmissionService(ctrl)
	route := routes.NewContestRoute(cs, ss)
	db := &testutils.MockDatabase{}

	mux := mux.NewRouter()

	mux.HandleFunc("/{id}/results/my", func(w http.ResponseWriter, r *http.Request) {
		route.GetMyContestResults(w, r)
	})

	handler := httputils.MockDatabaseMiddleware(mux, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mockUser := schemas.User{
			ID:    1,
			Role:  testStudent,
			Email: testExampleMail,
		}
		ctx := context.WithValue(r.Context(), httputils.UserKey, mockUser)
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()

	t.Run("Accept only GET", func(t *testing.T) {
		methods := []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
			req, err := http.NewRequest(method, server.URL+"/1/results/my", nil)
			if err != nil {
				t.Fatalf("Failed to create request: %v", err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("Failed to make request: %v", err)
			}
			defer resp.Body.Close()

			assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
		}
	})

	t.Run("Contest not found", func(t *testing.T) {
		cs.EXPECT().GetMyContestResults(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errors.ErrNotFound)

		resp, err := http.Get(server.URL + "/999/results/my")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})

	t.Run("Not authorized", func(t *testing.T) {
		cs.EXPECT().GetMyContestResults(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errors.ErrForbidden)

		resp, err := http.Get(server.URL + "/1/results/my")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	})

	t.Run("Success", func(t *testing.T) {
		submissionID := int64(10)
		results := &schemas.ContestResults{
			Contest: schemas.BaseContest{
				ID: int64(1),
			},
			TaskResults: []schemas.TaskResult{
				{
					Task: schemas.TaskInfo{
						ID: int64(1),
					},
					SubmissionCount:  5,
					BestScore:        80.5,
					BestSubmissionID: &submissionID,
				},
				{
					Task: schemas.TaskInfo{
						ID: int64(12),
					},
					SubmissionCount:  3,
					BestScore:        100.0,
					BestSubmissionID: &submissionID,
				},
			},
		}

		cs.EXPECT().GetMyContestResults(gomock.Any(), gomock.Any(), int64(1)).Return(results, nil)

		resp, err := http.Get(server.URL + "/1/results/my")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response: %v", err)
		}

		var response httputils.APIResponse[schemas.ContestResults]
		err = json.Unmarshal(body, &response)
		if err != nil {
			t.Fatalf("Failed to unmarshal response: %v", err)
		}

		assert.True(t, response.Ok)
		assert.Equal(t, int64(1), response.Data.Contest.ID)
		assert.Len(t, response.Data.TaskResults, 2)
		assert.Equal(t, int64(1), response.Data.TaskResults[0].Task.ID)
		assert.Equal(t, 5, response.Data.TaskResults[0].SubmissionCount)
		assert.InDelta(t, 80.5, response.Data.TaskResults[0].BestScore, 0.001)
		assert.NotNil(t, response.Data.TaskResults[0].BestSubmissionID)
		assert.Equal(t, int64(10), *response.Data.TaskResults[0].BestSubmissionID)
	})
}

func TestGetContestTasks(t *testing.T) {
	ctrl := gomock.NewController(t)
	cs := mock_service.NewMockContestService(ctrl)
	ss := mock_service.NewMockSubmissionService(ctrl)
	route := routes.NewContestRoute(cs, ss)
	db := &testutils.MockDatabase{}

	router := mux.NewRouter()
	router.HandleFunc("/{id}/tasks", func(w http.ResponseWriter, r *http.Request) {
		route.GetContestTasks(w, r)
	})

	handler := httputils.MockDatabaseMiddleware(router, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mockUser := schemas.User{
			ID:    1,
			Role:  testStudent,
			Email: testExampleMail,
		}
		ctx := context.WithValue(r.Context(), httputils.UserKey, mockUser)
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()

	t.Run("Accept only GET", func(t *testing.T) {
		methods := []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
			req, err := http.NewRequest(method, server.URL+"/1/tasks", nil)
			if err != nil {
				t.Fatalf("Failed to create request: %v", err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("Failed to make request: %v", err)
			}
			defer resp.Body.Close()

			assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
		}
	})

	t.Run("Not authorized - not a participant", func(t *testing.T) {
		cs.EXPECT().GetStartedTasksForContest(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errors.ErrForbidden)

		resp, err := http.Get(server.URL + "/1/tasks")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	})

	t.Run("Invalid status parameter", func(t *testing.T) {
		resp, err := http.Get(server.URL + "/1/tasks?status=invalid")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("Success without status filter - defaults to ongoing", func(t *testing.T) {
		now := time.Now()
		tasks := []schemas.ContestTask{
			{
				Task: schemas.TaskInfo{
					ID:    1,
					Title: "Test Task 1",
				},
				Creator:          schemas.UserInfo{Name: "Test Creator"},
				StartAt:          now.Add(-time.Hour),
				EndAt:            nil,
				IsSubmissionOpen: true,
			},
		}

		cs.EXPECT().GetStartedTasksForContest(gomock.Any(), gomock.Any(), int64(1), gomock.Any()).Return(tasks, nil)

		resp, err := http.Get(server.URL + "/1/tasks")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}

		var response httputils.APIResponse[[]schemas.ContestTask]
		err = json.Unmarshal(bodyBytes, &response)
		if err != nil {
			t.Fatalf("Failed to unmarshal response: %v", err)
		}

		assert.True(t, response.Ok)
		assert.Len(t, response.Data, 1)
		assert.Equal(t, "Test Task 1", response.Data[0].Task.Title)
	})

	t.Run("Success with status filter", func(t *testing.T) {
		now := time.Now()
		tasks := []schemas.ContestTask{
			{
				Task: schemas.TaskInfo{
					ID:    1,
					Title: "Ongoing Task",
				},
				Creator:          schemas.UserInfo{Name: "Test Creator"},
				StartAt:          now.Add(-time.Hour),
				EndAt:            nil,
				IsSubmissionOpen: true,
			},
		}

		cs.EXPECT().GetStartedTasksForContest(gomock.Any(), gomock.Any(), int64(1), gomock.Any()).Return(tasks, nil)

		resp, err := http.Get(server.URL + "/1/tasks?status=ongoing")
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

var studentUser = schemas.User{ID: 3, Role: types.UserRoleStudent}

func contestSetup(t *testing.T) (http.Handler, *mock_service.MockContestService) {
	ctrl := gomock.NewController(t)
	cs := mock_service.NewMockContestService(ctrl)
	route := routes.NewContestRoute(cs, mock_service.NewMockSubmissionService(ctrl))
	return newRouteHarness(func(r *mux.Router) { routes.RegisterContestRoutes(r, route) }, studentUser), cs
}

func TestContestRoutes(t *testing.T) {
	now := time.Now()
	userContests := &schemas.UserContestsWithStats{
		Ongoing:  []schemas.ContestWithStats{{ContestDetailed: schemas.ContestDetailed{BaseContest: schemas.BaseContest{ID: 1, StartAt: now}}}},
		Upcoming: []schemas.ContestWithStats{{ContestDetailed: schemas.ContestDetailed{BaseContest: schemas.BaseContest{ID: 2, StartAt: now}}}},
		Past:     []schemas.PastContestWithStats{{ContestDetailed: schemas.ContestDetailed{BaseContest: schemas.BaseContest{ID: 3, StartAt: now}}}},
	}
	ids := func(t *testing.T, w *httptest.ResponseRecorder) []int64 {
		var body httputils.APIResponse[[]schemas.ContestWithStats]
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		out := make([]int64, len(body.Data))
		for i, c := range body.Data {
			out[i] = c.ID
		}
		return out
	}

	runRouteCases(t, contestSetup, []routeCase[*mock_service.MockContestService]{
		{name: "active: ongoing then upcoming", method: http.MethodGet, path: pathContestsMyActive,
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetUserContests(any_, int64(3)).Return(userContests, nil)
			},
			status: http.StatusOK,
			check:  func(t *testing.T, w *httptest.ResponseRecorder) { assert.Equal(t, []int64{1, 2}, ids(t, w)) }},
		{name: "active: user missing", method: http.MethodGet, path: pathContestsMyActive,
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetUserContests(any_, int64(3)).Return(nil, errors.ErrNotFound)
			},
			status: http.StatusNotFound},
		{name: "active: wrong method", method: http.MethodPost, path: pathContestsMyActive, status: http.StatusMethodNotAllowed},
		{name: "past: only past", method: http.MethodGet, path: pathContestsMyPast,
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetUserContests(any_, int64(3)).Return(userContests, nil)
			},
			status: http.StatusOK,
			check:  func(t *testing.T, w *httptest.ResponseRecorder) { assert.Equal(t, []int64{3}, ids(t, w)) }},
		{name: "past: error", method: http.MethodGet, path: pathContestsMyPast,
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetUserContests(any_, int64(3)).Return(nil, errors.ErrNotFound)
			},
			status: http.StatusNotFound},
		{name: "past: wrong method", method: http.MethodDelete, path: pathContestsMyPast, status: http.StatusMethodNotAllowed},

		{name: "task progress: ok", method: http.MethodGet, path: pathContests1TasksUserStatistics,
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetTaskProgressForContest(any_, any_, int64(1)).Return([]schemas.TaskWithContestStats{}, nil)
			}, status: http.StatusOK},
		{name: "task progress: forbidden", method: http.MethodGet, path: pathContests1TasksUserStatistics,
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetTaskProgressForContest(any_, any_, int64(1)).Return(nil, errors.ErrForbidden)
			}, status: http.StatusForbidden},
		{name: "task progress: bad id", method: http.MethodGet, path: "/contests/x/tasks/user-statistics", status: http.StatusBadRequest},
		{name: "task progress: wrong method", method: http.MethodPost, path: pathContests1TasksUserStatistics, status: http.StatusMethodNotAllowed},

		{name: "contest task: ok", method: http.MethodGet, path: pathContests1Tasks9,
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetContestTask(any_, any_, int64(1), int64(9)).Return(&schemas.TaskDetailed{ID: 9}, nil)
			}, status: http.StatusOK},
		{name: "contest task: not started", method: http.MethodGet, path: pathContests1Tasks9,
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetContestTask(any_, any_, int64(1), int64(9)).Return(nil, errors.ErrTaskNotStarted)
			}, status: http.StatusForbidden},
		{name: "contest task: bad task id", method: http.MethodGet, path: "/contests/1/tasks/x", status: http.StatusBadRequest},
		{name: "contest task: bad contest id", method: http.MethodGet, path: "/contests/x/tasks/9", status: http.StatusBadRequest},
		{name: "contest task: wrong method", method: http.MethodPost, path: pathContests1Tasks9, status: http.StatusMethodNotAllowed},

		{name: "tasks: default status ongoing", method: http.MethodGet, path: pathContests1Tasks,
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetStartedTasksForContest(any_, any_, int64(1), types.ContestStatusOngoing).Return(nil, nil)
			}, status: http.StatusOK},
		{name: "tasks: past filter", method: http.MethodGet, path: "/contests/1/tasks?status=past",
			expect: func(cs *mock_service.MockContestService) {
				cs.EXPECT().GetStartedTasksForContest(any_, any_, int64(1), types.ContestStatusPast).Return(nil, nil)
			}, status: http.StatusOK},
		{name: "tasks: invalid status", method: http.MethodGet, path: "/contests/1/tasks?status=soon", status: http.StatusBadRequest},
	})
}
