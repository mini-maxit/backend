package routes_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/mini-maxit/backend/internal/api/http/httputils"
	"github.com/mini-maxit/backend/internal/api/http/routes"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var studentUser = schemas.User{ID: 3, Role: types.UserRoleStudent}

// ---- contests (participant-facing) ----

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

// ---- submissions ----

func submissionSetup(t *testing.T) (http.Handler, *mock_service.MockSubmissionService) {
	ctrl := gomock.NewController(t)
	ss := mock_service.NewMockSubmissionService(ctrl)
	route := routes.NewSubmissionRoutes(ss, mock_service.NewMockQueueService(ctrl), mock_service.NewMockTaskService(ctrl))
	return newRouteHarness(func(r *mux.Router) { routes.RegisterSubmissionRoutes(r, route) }, studentUser), ss
}

func TestSubmissionRoutes(t *testing.T) {
	page := &schemas.PaginatedResult[[]schemas.Submission]{}
	runRouteCases(t, submissionSetup, []routeCase[*mock_service.MockSubmissionService]{
		{name: "my: uses current user", method: http.MethodGet, path: pathSubmissionsMy,
			expect: func(ss *mock_service.MockSubmissionService) {
				ss.EXPECT().GetAllForUser(any_, int64(3), any_, any_).Return(page, nil)
			}, status: http.StatusOK},
		{name: "my: error", method: http.MethodGet, path: pathSubmissionsMy,
			expect: func(ss *mock_service.MockSubmissionService) {
				ss.EXPECT().GetAllForUser(any_, int64(3), any_, any_).Return(nil, errors.ErrPermissionDenied)
			}, status: http.StatusForbidden},
		{name: "my: wrong method", method: http.MethodPost, path: pathSubmissionsMy, status: http.StatusMethodNotAllowed},

		{name: "for user: ok", method: http.MethodGet, path: pathSubmissionsUsers7,
			expect: func(ss *mock_service.MockSubmissionService) {
				ss.EXPECT().GetAllForUser(any_, int64(7), any_, any_).Return(page, nil)
			}, status: http.StatusOK},
		{name: "for user: student viewing someone else", method: http.MethodGet, path: pathSubmissionsUsers7,
			expect: func(ss *mock_service.MockSubmissionService) {
				ss.EXPECT().GetAllForUser(any_, int64(7), any_, any_).Return(nil, errors.ErrPermissionDenied)
			}, status: http.StatusForbidden},
		{name: "for user: bad id", method: http.MethodGet, path: "/submissions/users/x", status: http.StatusBadRequest},
		{name: "for user: wrong method", method: http.MethodDelete, path: pathSubmissionsUsers7, status: http.StatusMethodNotAllowed},

		{name: "all: groupBy needs userId", method: http.MethodGet, path: "/submissions?groupBy=task", status: http.StatusBadRequest},
		{name: "all: bad contestId", method: http.MethodGet, path: "/submissions?contestId=x", status: http.StatusBadRequest},
		{name: "all: grouped", method: http.MethodGet, path: "/submissions?groupBy=task&userId=3",
			expect: func(ss *mock_service.MockSubmissionService) {
				ss.EXPECT().GetGroups(any_, any_, int64(3), "task", nil, nil, any_).Return(&schemas.PaginatedResult[[]schemas.SubmissionGroup]{}, nil)
			}, status: http.StatusOK},
	})
}

func multipartBody(t *testing.T, fields map[string]string, fileField, fileName, content string) (*bytes.Buffer, string) {
	t.Helper()
	buf := &bytes.Buffer{}
	mw := multipart.NewWriter(buf)
	for k, v := range fields {
		require.NoError(t, mw.WriteField(k, v))
	}
	if fileField != "" {
		fw, err := mw.CreateFormFile(fileField, fileName)
		require.NoError(t, err)
		_, err = fw.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, mw.Close())
	return buf, mw.FormDataContentType()
}

func TestSubmitSolution_Validation(t *testing.T) {
	post := func(h http.Handler, fields map[string]string, withFile bool) *httptest.ResponseRecorder {
		file := ""
		if withFile {
			file = "solution"
		}
		body, ct := multipartBody(t, fields, file, "main.cpp", "int main(){}")
		req := httptest.NewRequest(http.MethodPost, "/submissions/submit", body)
		req.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	t.Run("missing task id", func(t *testing.T) {
		h, _ := submissionSetup(t)
		assert.Equal(t, http.StatusBadRequest, post(h, map[string]string{fieldLanguageID: "1"}, true).Code)
	})
	t.Run("missing file", func(t *testing.T) {
		h, _ := submissionSetup(t)
		assert.Equal(t, http.StatusBadRequest, post(h, map[string]string{fieldTaskID: "1", fieldLanguageID: "1"}, false).Code)
	})
	t.Run("invalid language", func(t *testing.T) {
		h, _ := submissionSetup(t)
		assert.Equal(t, http.StatusBadRequest, post(h, map[string]string{fieldTaskID: "1", fieldLanguageID: "x"}, true).Code)
	})
	t.Run("invalid contest", func(t *testing.T) {
		h, _ := submissionSetup(t)
		assert.Equal(t, http.StatusBadRequest, post(h, map[string]string{fieldTaskID: "1", fieldLanguageID: "1", "contestID": "x"}, true).Code)
	})
	t.Run("contest submission ok", func(t *testing.T) {
		h, ss := submissionSetup(t)
		contestID := int64(5)
		ss.EXPECT().Submit(any_, any_, int64(1), int64(2), &contestID, any_).Return(int64(77), nil)
		w := post(h, map[string]string{fieldTaskID: "1", fieldLanguageID: "2", "contestID": "5"}, true)
		require.Equal(t, http.StatusOK, w.Code)
		var body httputils.APIResponse[map[string]int64]
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		assert.Equal(t, int64(77), body.Data["submissionId"])
	})
	t.Run("contest closed", func(t *testing.T) {
		h, ss := submissionSetup(t)
		ss.EXPECT().Submit(any_, any_, int64(1), int64(2), any_, any_).Return(int64(0), errors.ErrContestSubmissionClosed)
		assert.Equal(t, http.StatusForbidden, post(h, map[string]string{fieldTaskID: "1", fieldLanguageID: "2"}, true).Code)
	})
}

// ---- tasks ----

func taskSetup(t *testing.T) (http.Handler, *mock_service.MockTaskService) {
	ctrl := gomock.NewController(t)
	ts := mock_service.NewMockTaskService(ctrl)
	route := routes.NewTaskRoute(ts)
	return newRouteHarness(func(r *mux.Router) { routes.RegisterTaskRoutes(r, route) }, studentUser), ts
}

func TestTaskRoutes(t *testing.T) {
	runRouteCases(t, taskSetup, []routeCase[*mock_service.MockTaskService]{
		{name: "my tasks: ok", method: http.MethodGet, path: pathTasksMy,
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().GetMyLiveTasks(any_, any_, any_).Return(&schemas.MyTasksResponse{}, nil)
			}, status: http.StatusOK},
		{name: "my tasks: error", method: http.MethodGet, path: pathTasksMy,
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().GetMyLiveTasks(any_, any_, any_).Return(nil, errors.ErrForbidden)
			}, status: http.StatusForbidden},
		{name: "my tasks: wrong method", method: http.MethodPost, path: pathTasksMy, status: http.StatusMethodNotAllowed},
		{name: "task: ok", method: http.MethodGet, path: pathTasks9,
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().Get(any_, any_, int64(9)).Return(&schemas.TaskDetailed{ID: 9}, nil)
			}, status: http.StatusOK},
		{name: "task: not found", method: http.MethodGet, path: pathTasks9,
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().Get(any_, any_, int64(9)).Return(nil, errors.ErrTaskNotFound)
			}, status: http.StatusNotFound},
		{name: "task: bad id", method: http.MethodGet, path: "/tasks/x", status: http.StatusBadRequest},
		{name: "task: wrong method", method: http.MethodPost, path: pathTasks9, status: http.StatusMethodNotAllowed},
	})
}

// ---- tasks management ----

func taskMgmtSetup(t *testing.T) (http.Handler, *mock_service.MockTaskService) {
	ctrl := gomock.NewController(t)
	ts := mock_service.NewMockTaskService(ctrl)
	route := routes.NewTasksManagementRoute(ts)
	return newRouteHarness(func(r *mux.Router) { routes.RegisterTasksManagementRoutes(r, route) },
		schemas.User{ID: 2, Role: types.UserRoleTeacher}), ts
}

func TestTasksManagementRoutes(t *testing.T) {
	runRouteCases(t, taskMgmtSetup, []routeCase[*mock_service.MockTaskService]{
		{name: "managed: default scope", method: http.MethodGet, path: "/tasks/managed",
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().GetManagedTasks(any_, any_, false, any_).Return(schemas.PaginatedResult[[]schemas.ManagedTask]{}, nil)
			}, status: http.StatusOK},
		{name: "managed: scope all", method: http.MethodGet, path: "/tasks/managed?scope=all",
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().GetManagedTasks(any_, any_, true, any_).Return(schemas.PaginatedResult[[]schemas.ManagedTask]{}, errors.ErrForbidden)
			}, status: http.StatusForbidden},
		{name: "managed: bad scope", method: http.MethodGet, path: "/tasks/managed?scope=x", status: http.StatusBadRequest},
		{name: "managed: wrong method", method: http.MethodPost, path: "/tasks/managed", status: http.StatusMethodNotAllowed},
		{name: "upload: wrong method on collection", method: http.MethodGet, path: "/tasks", status: http.StatusMethodNotAllowed},
	})
}

func TestUploadTask(t *testing.T) {
	post := func(h http.Handler, title, fileName string) *httptest.ResponseRecorder {
		fields := map[string]string{}
		if title != "" {
			fields["title"] = title
		}
		fileField := ""
		if fileName != "" {
			fileField = "archive"
		}
		body, ct := multipartBody(t, fields, fileField, fileName, "PK")
		req := httptest.NewRequest(http.MethodPost, "/tasks", body)
		req.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	t.Run("not multipart", func(t *testing.T) {
		h, _ := taskMgmtSetup(t)
		assert.Equal(t, http.StatusBadRequest, serve(h, http.MethodPost, "/tasks", `{}`).Code)
	})
	t.Run("missing title", func(t *testing.T) {
		h, _ := taskMgmtSetup(t)
		assert.Equal(t, http.StatusBadRequest, post(h, "", "task.zip").Code)
	})
	t.Run("missing archive", func(t *testing.T) {
		h, _ := taskMgmtSetup(t)
		assert.Equal(t, http.StatusBadRequest, post(h, "Sum", "").Code)
	})
	t.Run("wrong archive type", func(t *testing.T) {
		h, _ := taskMgmtSetup(t)
		w := post(h, "Sum", "task.rar")
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "task.rar")
	})
	t.Run("create fails", func(t *testing.T) {
		h, ts := taskMgmtSetup(t)
		ts.EXPECT().Create(any_, any_, any_).Return(int64(0), errors.ErrTaskExists)
		assert.Equal(t, http.StatusConflict, post(h, "Sum", "task.zip").Code)
	})
	t.Run("processing fails", func(t *testing.T) {
		h, ts := taskMgmtSetup(t)
		ts.EXPECT().Create(any_, any_, any_).Return(int64(4), nil)
		ts.EXPECT().ProcessAndUpload(any_, any_, int64(4), any_).Return(errors.ErrIOCountMismatch)
		assert.Equal(t, http.StatusBadRequest, post(h, "Sum", "task.tar.gz").Code)
	})
	t.Run("ok", func(t *testing.T) {
		h, ts := taskMgmtSetup(t)
		ts.EXPECT().Create(any_, any_, any_).DoAndReturn(func(_, _ any, task *schemas.Task) (int64, error) {
			assert.Equal(t, "Sum", task.Title)
			assert.Equal(t, int64(2), task.CreatedBy)
			return 4, nil
		})
		ts.EXPECT().ProcessAndUpload(any_, any_, int64(4), any_).Return(nil)
		w := post(h, "Sum", "task.zip")
		require.Equal(t, http.StatusOK, w.Code)
		var body httputils.APIResponse[schemas.TaskCreateResponse]
		require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
		assert.Equal(t, int64(4), body.Data.ID)
	})
}

// ---- users ----

func userSetup(t *testing.T) (http.Handler, *mock_service.MockUserService) {
	ctrl := gomock.NewController(t)
	us := mock_service.NewMockUserService(ctrl)
	route := routes.NewUserRoute(us)
	return newRouteHarness(func(r *mux.Router) { routes.RegisterUserRoutes(r, route) },
		schemas.User{ID: 1, Role: types.UserRoleAdmin}), us
}

func TestUserAdminRoutes(t *testing.T) {
	runRouteCases(t, userSetup, []routeCase[*mock_service.MockUserService]{
		{name: "reset password: ok", method: http.MethodPost, path: pathUsers7PasswordReset,
			expect: func(us *mock_service.MockUserService) {
				us.EXPECT().ResetPassword(any_, any_, int64(7)).Return("N3w!pass", nil)
			},
			status: http.StatusOK,
			check: func(t *testing.T, w *httptest.ResponseRecorder) {
				var body httputils.APIResponse[schemas.UserResetPasswordResponse]
				require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
				assert.Equal(t, "N3w!pass", body.Data.NewPassword)
			}},
		{name: "reset password: forbidden", method: http.MethodPost, path: pathUsers7PasswordReset,
			expect: func(us *mock_service.MockUserService) {
				us.EXPECT().ResetPassword(any_, any_, int64(7)).Return("", errors.ErrForbidden)
			},
			status: http.StatusForbidden},
		{name: "reset password: bad id", method: http.MethodPost, path: "/users/x/password/reset", status: http.StatusBadRequest},
		{name: "reset password: wrong method", method: http.MethodGet, path: pathUsers7PasswordReset, status: http.StatusMethodNotAllowed},
		{name: "delete: ok", method: http.MethodDelete, path: pathUsers7,
			expect: func(us *mock_service.MockUserService) { us.EXPECT().Delete(any_, any_, int64(7)).Return(nil) },
			status: http.StatusOK},
		{name: "delete: not found", method: http.MethodDelete, path: pathUsers7,
			expect: func(us *mock_service.MockUserService) {
				us.EXPECT().Delete(any_, any_, int64(7)).Return(errors.ErrUserNotFound)
			},
			status: http.StatusNotFound},
		{name: "delete: bad id", method: http.MethodDelete, path: "/users/x", status: http.StatusBadRequest},
		{name: "restore: ok", method: http.MethodPost, path: "/users/7/restore",
			expect: func(us *mock_service.MockUserService) { us.EXPECT().Restore(any_, any_, int64(7)).Return(nil) },
			status: http.StatusOK},
		{name: "restore: wrong method", method: http.MethodGet, path: "/users/7/restore", status: http.StatusMethodNotAllowed},
		{name: "users/{id}: wrong method", method: http.MethodPut, path: pathUsers7, status: http.StatusMethodNotAllowed},
	})

	t.Run("create users is not implemented", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		route := routes.NewUserRoute(mock_service.NewMockUserService(ctrl))
		w := httptest.NewRecorder()
		route.CreateUsers(w, httptest.NewRequest(http.MethodPost, "/users", nil))
		assert.Equal(t, http.StatusNotImplemented, w.Code)
	})
}

// ---- workers ----

func workerSetup(t *testing.T) (http.Handler, *mock_service.MockWorkerService) {
	ctrl := gomock.NewController(t)
	ws := mock_service.NewMockWorkerService(ctrl)
	route := routes.NewWorkerRoute(ws)
	return newRouteHarness(func(r *mux.Router) { routes.RegisterWorkerRoutes(r, route) },
		schemas.User{ID: 1, Role: types.UserRoleAdmin}), ws
}

func TestWorkerRoutes(t *testing.T) {
	runRouteCases(t, workerSetup, []routeCase[*mock_service.MockWorkerService]{
		{name: "status: ok", method: http.MethodGet, path: pathStatus,
			expect: func(ws *mock_service.MockWorkerService) {
				ws.EXPECT().GetStatus(any_).Return(&schemas.WorkersStatus{TotalWorkers: 2}, nil)
			}, status: http.StatusOK},
		{name: "status: timeout", method: http.MethodGet, path: pathStatus,
			expect: func(ws *mock_service.MockWorkerService) { ws.EXPECT().GetStatus(any_).Return(nil, errors.ErrTimeout) },
			status: http.StatusGatewayTimeout},
		{name: "status: wrong method", method: http.MethodPost, path: pathStatus, status: http.StatusMethodNotAllowed},
		{name: "queue status: ok", method: http.MethodGet, path: pathQueueStatus,
			expect: func(ws *mock_service.MockWorkerService) {
				ws.EXPECT().GetQueueStatus(any_).Return(&schemas.QueueStatus{Connected: true}, nil)
			}, status: http.StatusOK},
		{name: "queue status: forbidden", method: http.MethodGet, path: pathQueueStatus,
			expect: func(ws *mock_service.MockWorkerService) {
				ws.EXPECT().GetQueueStatus(any_).Return(nil, errors.ErrForbidden)
			},
			status: http.StatusForbidden},
		{name: "queue status: wrong method", method: http.MethodPost, path: pathQueueStatus, status: http.StatusMethodNotAllowed},
		{name: "reconnect: ok", method: http.MethodPost, path: pathQueueReconnect,
			expect: func(ws *mock_service.MockWorkerService) { ws.EXPECT().ReconnectQueue(any_).Return(nil) },
			status: http.StatusOK},
		{name: "reconnect: queue down", method: http.MethodPost, path: pathQueueReconnect,
			expect: func(ws *mock_service.MockWorkerService) {
				ws.EXPECT().ReconnectQueue(any_).Return(errors.ErrQueueNotConnected)
			},
			status: http.StatusServiceUnavailable},
		{name: "reconnect: wrong method", method: http.MethodGet, path: pathQueueReconnect, status: http.StatusMethodNotAllowed},
	})
}

// ---- auth ----

func TestLogout(t *testing.T) {
	ctrl := gomock.NewController(t)
	route := routes.NewAuthRoute(mock_service.NewMockUserService(ctrl), mock_service.NewMockAuthService(ctrl), "/api/v1/auth/refresh", true)
	h := newRouteHarness(func(r *mux.Router) { routes.RegisterAuthRoute(r, route) }, studentUser)

	w := serve(h, http.MethodPost, "/logout", "")
	require.Equal(t, http.StatusOK, w.Code)
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 1)
	c := cookies[0]
	assert.Equal(t, "refresh_token", c.Name)
	assert.Empty(t, c.Value)
	assert.Negative(t, c.MaxAge, "cookie is expired")
	assert.True(t, c.HttpOnly)
	assert.True(t, c.Secure)
	assert.Equal(t, "/api/v1/auth/refresh", c.Path)

	assert.Equal(t, http.StatusMethodNotAllowed, serve(h, http.MethodGet, "/logout", "").Code)
}
