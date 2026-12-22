package routes_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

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
	"gorm.io/gorm"
)

func TestGetAll(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ss := mock_service.NewMockSubmissionService(ctrl)
	ts := mock_service.NewMockTaskService(ctrl)
	qs := mock_service.NewMockQueueService(ctrl)
	route := routes.NewSubmissionRoutes(ss, qs, ts)
	db := &testutils.MockDatabase{}
	handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetAll), db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mockUser := schemas.User{
			ID:    1,
			Role:  testAdmin,
			Email: testExampleMail,
		}
		ctx := r.Context()
		ctx = context.WithValue(ctx, httputils.UserKey, mockUser)
		ctx = context.WithValue(ctx, httputils.QueryParamsKey, map[string]interface{}{})
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()

	t.Run("Accept only GET", func(t *testing.T) {
		methods := []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
			req, err := http.NewRequest(method, server.URL, nil)
			require.NoError(t, err)
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
		}
	})

	t.Run("Internal server error", func(t *testing.T) {
		ss.EXPECT().GetAll(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, gorm.ErrInvalidDB).Times(1)

		resp, err := http.Get(server.URL)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Internal server error")
	})

	t.Run("Success with empty list", func(t *testing.T) {
		submissions := schemas.NewPaginatedResult([]schemas.Submission{}, 0, 0, 0)
		ss.EXPECT().GetAll(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(&submissions, nil).Times(1)

		resp, err := http.Get(server.URL)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		response := &httputils.APIResponse[schemas.PaginatedResult[[]schemas.Submission]]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)
		assert.Empty(t, response.Data.Items)
	})

	t.Run("Success with submissions", func(t *testing.T) {
		submissions := []schemas.Submission{
			{
				ID:     1,
				Status: types.SubmissionStatusEvaluated,
			},
			{
				ID:     2,
				Status: types.SubmissionStatusReceived,
			},
		}
		submissionresponse := schemas.NewPaginatedResult(submissions, 0, 2, 2)
		ss.EXPECT().GetAll(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(&submissionresponse, nil).Times(1)

		resp, err := http.Get(server.URL)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		response := &httputils.APIResponse[schemas.PaginatedResult[[]schemas.Submission]]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)
		assert.Equal(t, submissionresponse, response.Data)
	})
}

func TestGetByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ss := mock_service.NewMockSubmissionService(ctrl)
	ts := mock_service.NewMockTaskService(ctrl)
	qs := mock_service.NewMockQueueService(ctrl)
	route := routes.NewSubmissionRoutes(ss, qs, ts)
	db := &testutils.MockDatabase{}

	mux := mux.NewRouter()
	mux.HandleFunc("/{id}", route.GetByID)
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
			require.NoError(t, err)
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
		}
	})

	t.Run("Invalid submission ID", func(t *testing.T) {
		resp, err := http.Get(server.URL + "/invalid")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Invalid submission id")
	})

	t.Run("Internal server error", func(t *testing.T) {
		ss.EXPECT().Get(gomock.Any(), int64(1), gomock.Any()).Return(nil, gorm.ErrInvalidDB).Times(1)

		resp, err := http.Get(server.URL + "/1")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Internal server error")
	})

	t.Run("Success", func(t *testing.T) {
		submission := schemas.SubmissionDetailed{
			Submission: schemas.Submission{ID: 1,
				Status: types.SubmissionStatusEvaluated},
		}
		ss.EXPECT().Get(gomock.Any(), int64(1), gomock.Any()).Return(&submission, nil).Times(1)

		resp, err := http.Get(server.URL + "/1")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		response := &httputils.APIResponse[schemas.SubmissionDetailed]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)
		assert.Equal(t, submission, response.Data)
	})
}

func TestGetAllForTask(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ss := mock_service.NewMockSubmissionService(ctrl)
	ts := mock_service.NewMockTaskService(ctrl)
	qs := mock_service.NewMockQueueService(ctrl)
	route := routes.NewSubmissionRoutes(ss, qs, ts)
	db := &testutils.MockDatabase{}

	mux := mux.NewRouter()
	mux.HandleFunc("/task/{id}", route.GetAllForTask)
	handler := httputils.MockDatabaseMiddleware(mux, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mockUser := schemas.User{
			ID:    1,
			Role:  testAdmin,
			Email: testExampleMail,
		}
		ctx := r.Context()
		ctx = context.WithValue(ctx, httputils.UserKey, mockUser)
		ctx = context.WithValue(ctx, httputils.QueryParamsKey, map[string]interface{}{})
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()

	t.Run("Accept only GET", func(t *testing.T) {
		methods := []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
			req, err := http.NewRequest(method, server.URL+"/task/1", nil)
			require.NoError(t, err)
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
		}
	})

	t.Run("Invalid task ID", func(t *testing.T) {
		resp, err := http.Get(server.URL + "/task/invalid")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Invalid task id")
	})

	t.Run("Internal server error", func(t *testing.T) {
		ss.EXPECT().GetAllForTask(gomock.Any(), int64(1), gomock.Any(), gomock.Any()).Return(nil, gorm.ErrInvalidDB).Times(1)

		resp, err := http.Get(server.URL + "/task/1")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Submission service temporarily unavailable")
	})

	t.Run("Success", func(t *testing.T) {
		submissions := schemas.NewPaginatedResult([]schemas.Submission{
			{ID: 1, Status: types.SubmissionStatusEvaluated},
			{ID: 2, Status: types.SubmissionStatusReceived},
		}, 2, 1, 2)
		ss.EXPECT().GetAllForTask(gomock.Any(), int64(1), gomock.Any(), gomock.Any()).Return(&submissions, nil).Times(1)

		resp, err := http.Get(server.URL + "/task/1")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		response := &httputils.APIResponse[schemas.PaginatedResult[[]schemas.Submission]]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)
		assert.Equal(t, submissions, response.Data)
	})
}

func TestGetAvailableLanguages(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ss := mock_service.NewMockSubmissionService(ctrl)
	ts := mock_service.NewMockTaskService(ctrl)
	qs := mock_service.NewMockQueueService(ctrl)
	route := routes.NewSubmissionRoutes(ss, qs, ts)
	db := &testutils.MockDatabase{}
	handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetAvailableLanguages), db)

	server := httptest.NewServer(handler)
	defer server.Close()

	t.Run("Internal server error", func(t *testing.T) {
		ss.EXPECT().GetAvailableLanguages(gomock.Any()).Return(nil, gorm.ErrInvalidDB).Times(1)

		resp, err := http.Get(server.URL)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Language service temporarily unavailable")
	})

	t.Run("Success", func(t *testing.T) {
		languages := []schemas.LanguageConfig{
			{ID: 1, Type: "Go", Version: "1.21", FileExtension: ".go"},
			{ID: 2, Type: "Python", Version: "3.11", FileExtension: ".py"},
		}
		ss.EXPECT().GetAvailableLanguages(gomock.Any()).Return(languages, nil).Times(1)

		resp, err := http.Get(server.URL)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		response := &httputils.APIResponse[[]schemas.LanguageConfig]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)
		assert.Equal(t, languages, response.Data)
	})
}

func TestSubmitSolution(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ss := mock_service.NewMockSubmissionService(ctrl)
	ts := mock_service.NewMockTaskService(ctrl)
	qs := mock_service.NewMockQueueService(ctrl)
	route := routes.NewSubmissionRoutes(ss, qs, ts)
	db := &testutils.MockDatabase{}
	handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.SubmitSolution), db)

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

	t.Run("Accept only POST", func(t *testing.T) {
		methods := []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
			req, err := http.NewRequest(method, server.URL, nil)
			require.NoError(t, err)
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
		}
	})

	t.Run("Missing task ID", func(t *testing.T) {
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.Close()

		req, err := http.NewRequest(http.MethodPost, server.URL, body)
		require.NoError(t, err)
		req.Header.Set("Content-Type", writer.FormDataContentType())

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Task ID is required")
	})

	t.Run("Invalid task ID", func(t *testing.T) {
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("taskID", "invalid")
		writer.Close()

		req, err := http.NewRequest(http.MethodPost, server.URL, body)
		require.NoError(t, err)
		req.Header.Set("Content-Type", writer.FormDataContentType())

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Invalid task ID")
	})

	t.Run("Missing solution file", func(t *testing.T) {
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("taskID", "1")
		writer.Close()

		req, err := http.NewRequest(http.MethodPost, server.URL, body)
		require.NoError(t, err)
		req.Header.Set("Content-Type", writer.FormDataContentType())

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "No solution file found")
	})

	t.Run("Missing language ID", func(t *testing.T) {
		// Create a temporary file for testing
		tmpDir := t.TempDir()
		tmpFile := filepath.Join(tmpDir, "solution.go")
		err := os.WriteFile(tmpFile, []byte("package main\nfunc main() {}"), 0644)
		require.NoError(t, err)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("taskID", "1")

		file, err := os.Open(tmpFile)
		require.NoError(t, err)
		defer file.Close()

		part, err := writer.CreateFormFile("solution", filepath.Base(tmpFile))
		require.NoError(t, err)
		_, err = io.Copy(part, file)
		require.NoError(t, err)
		writer.Close()

		req, err := http.NewRequest(http.MethodPost, server.URL, body)
		require.NoError(t, err)
		req.Header.Set("Content-Type", writer.FormDataContentType())

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Language ID is required")
	})

	t.Run("Invalid language ID", func(t *testing.T) {
		tmpDir := t.TempDir()
		tmpFile := filepath.Join(tmpDir, "solution.go")
		err := os.WriteFile(tmpFile, []byte("package main\nfunc main() {}"), 0644)
		require.NoError(t, err)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("taskID", "1")
		writer.WriteField("languageID", "invalid")

		file, err := os.Open(tmpFile)
		require.NoError(t, err)
		defer file.Close()

		part, err := writer.CreateFormFile("solution", filepath.Base(tmpFile))
		require.NoError(t, err)
		_, err = io.Copy(part, file)
		require.NoError(t, err)
		writer.Close()

		req, err := http.NewRequest(http.MethodPost, server.URL, body)
		require.NoError(t, err)
		req.Header.Set("Content-Type", writer.FormDataContentType())

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Invalid language ID")
	})

	t.Run("Task not found", func(t *testing.T) {
		tmpDir := t.TempDir()
		tmpFile := filepath.Join(tmpDir, "solution.go")
		err := os.WriteFile(tmpFile, []byte("package main\nfunc main() {}"), 0644)
		require.NoError(t, err)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("taskID", "999")
		writer.WriteField("languageID", "1")

		file, err := os.Open(tmpFile)
		require.NoError(t, err)
		defer file.Close()

		part, err := writer.CreateFormFile("solution", filepath.Base(tmpFile))
		require.NoError(t, err)
		_, err = io.Copy(part, file)
		require.NoError(t, err)
		writer.Close()

		ss.EXPECT().Submit(gomock.Any(), gomock.Any(), int64(999), int64(1), nil, gomock.Any()).Return(int64(0), errors.ErrNotFound).Times(1)

		req, err := http.NewRequest(http.MethodPost, server.URL, body)
		require.NoError(t, err)
		req.Header.Set("Content-Type", writer.FormDataContentType())

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(bodyBytes), "Requested resource not found")
	})

	t.Run("Success", func(t *testing.T) {
		tmpDir := t.TempDir()
		tmpFile := filepath.Join(tmpDir, "solution.go")
		err := os.WriteFile(tmpFile, []byte("package main\nfunc main() {}"), 0644)
		require.NoError(t, err)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("taskID", "1")
		writer.WriteField("languageID", "1")

		file, err := os.Open(tmpFile)
		require.NoError(t, err)
		defer file.Close()

		part, err := writer.CreateFormFile("solution", filepath.Base(tmpFile))
		require.NoError(t, err)
		_, err = io.Copy(part, file)
		require.NoError(t, err)
		writer.Close()

		ss.EXPECT().Submit(gomock.Any(), gomock.Any(), int64(1), int64(1), nil, gomock.Any()).Return(int64(123), nil).Times(1)

		req, err := http.NewRequest(http.MethodPost, server.URL, body)
		require.NoError(t, err)
		req.Header.Set("Content-Type", writer.FormDataContentType())

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		response := &httputils.APIResponse[map[string]int64]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)
		assert.Equal(t, int64(123), response.Data["submissionId"])
	})
}

func TestGetAllGroupBy(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ss := mock_service.NewMockSubmissionService(ctrl)
	route := routes.NewSubmissionRoutes(ss, mock_service.NewMockQueueService(ctrl), mock_service.NewMockTaskService(ctrl))
	handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetAll), &testutils.MockDatabase{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), httputils.UserKey, schemas.User{ID: 1, Role: testAdmin, Email: testExampleMail})
		ctx = context.WithValue(ctx, httputils.QueryParamsKey, map[string]interface{}{})
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()

	t.Run("groupBy without userId is a bad request", func(t *testing.T) {
		resp, err := http.Get(server.URL + "?groupBy=task")
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("groupBy returns groups instead of submissions", func(t *testing.T) {
		taskID := int64(3)
		groups := schemas.NewPaginatedResult([]schemas.SubmissionGroup{{Key: "3", Label: "Two Sum", Count: 2}}, 0, 10, 1)
		ss.EXPECT().GetGroups(gomock.Any(), gomock.Any(), int64(7), "task", &taskID, nil, gomock.Any()).Return(&groups, nil)

		resp, err := http.Get(server.URL + "?groupBy=task&userId=7&taskId=3")
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		response := &httputils.APIResponse[schemas.PaginatedResult[[]schemas.SubmissionGroup]]{}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(response))
		assert.Equal(t, groups.Items, response.Data.Items)
	})
}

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
