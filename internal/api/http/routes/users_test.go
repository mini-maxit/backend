package routes_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
	"gorm.io/gorm"
)

const (
	oldPass = "OldPass123!"
	newPass = "NewPass123!"
)

func TestGetAllUsers(t *testing.T) {
	// Setup
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	us := mock_service.NewMockUserService(ctrl)
	route := routes.NewUserRoute(us)
	db := &testutils.MockDatabase{}

	t.Run("Accept only GET", func(t *testing.T) {
		methods := []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
			handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetAllUsers), db)
			server := httptest.NewServer(handler)
			defer server.Close()

			req, err := http.NewRequest(method, server.URL, nil)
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

	t.Run("Internal server error", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleTeacher})
			ctx = context.WithValue(ctx, httputils.QueryParamsKey, map[string]any{})
			route.GetAllUsers(w, r.WithContext(ctx))
		})
		server := httptest.NewServer(handler)
		defer server.Close()

		us.EXPECT().GetAll(gomock.Any(), gomock.Any(), "", "", false).Return(schemas.PaginatedResult[[]schemas.User]{}, gorm.ErrInvalidDB).Times(1)

		resp, err := http.Get(server.URL)
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		bodyString := string(bodyBytes)

		assert.Contains(t, bodyString, "Internal server error")
	})

	t.Run("Success", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleTeacher})
			ctx = context.WithValue(ctx, httputils.QueryParamsKey, map[string]any{})
			route.GetAllUsers(w, r.WithContext(ctx))
		})
		server := httptest.NewServer(handler)
		defer server.Close()

		expectedUsers := []schemas.User{
			{ID: 1, Name: testUserName, Email: testUser1Email, Role: types.UserRoleStudent},
			{ID: 2, Name: "User2", Email: "user2@email.com", Role: types.UserRoleAdmin},
		}

		paginatedResult := schemas.NewPaginatedResult(expectedUsers, 0, 0, int64(len(expectedUsers)))
		us.EXPECT().GetAll(gomock.Any(), gomock.Any(), "", "", false).Return(paginatedResult, nil).Times(1)

		resp, err := http.Get(server.URL)
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		response := &httputils.APIResponse[schemas.PaginatedResult[[]schemas.User]]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)
		require.Len(t, response.Data.Items, 2)
		assert.Equal(t, testUser1Email, response.Data.Items[0].Email)
		assert.NotContains(t, string(bodyBytes), `"role"`, "teachers do not see roles")
	})

	t.Run("Admin sees roles", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		ctx := context.WithValue(req.Context(), httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleAdmin})
		ctx = context.WithValue(ctx, httputils.QueryParamsKey, map[string]any{})
		us.EXPECT().GetAll(gomock.Any(), gomock.Any(), "", "", false).
			Return(schemas.NewPaginatedResult([]schemas.User{{ID: 2, Role: types.UserRoleTeacher}}, 0, 0, 1), nil).Times(1)
		w := httptest.NewRecorder()
		httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetAllUsers), db).ServeHTTP(w, req.WithContext(ctx))
		assert.Contains(t, w.Body.String(), `"role":"teacher"`)
	})

	t.Run("Passes search and role filters", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleTeacher})
			ctx = context.WithValue(ctx, httputils.QueryParamsKey, map[string]any{"search": "jan", "role": "teacher"})
			route.GetAllUsers(w, r.WithContext(ctx))
		})
		server := httptest.NewServer(handler)
		defer server.Close()

		us.EXPECT().GetAll(gomock.Any(), gomock.Any(), "jan", "teacher", false).
			Return(schemas.NewPaginatedResult([]schemas.User{}, 0, 0, 0), nil).Times(1)

		resp, err := http.Get(server.URL)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("Rejects invalid role", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleTeacher})
			ctx = context.WithValue(ctx, httputils.QueryParamsKey, map[string]any{"role": "superuser"})
			route.GetAllUsers(w, r.WithContext(ctx))
		})
		server := httptest.NewServer(handler)
		defer server.Close()

		resp, err := http.Get(server.URL)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("Success with empty list", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleTeacher})
			ctx = context.WithValue(ctx, httputils.QueryParamsKey, map[string]any{})
			route.GetAllUsers(w, r.WithContext(ctx))
		})
		server := httptest.NewServer(handler)
		defer server.Close()

		emptyResult := schemas.NewPaginatedResult([]schemas.User{}, 0, 0, 0)
		us.EXPECT().GetAll(gomock.Any(), gomock.Any(), "", "", false).Return(emptyResult, nil).Times(1)

		resp, err := http.Get(server.URL)
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		response := &httputils.APIResponse[schemas.PaginatedResult[[]schemas.User]]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)
		assert.Empty(t, response.Data.Items)
	})

	t.Run("Forbidden for students", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		ctx := context.WithValue(req.Context(), httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleStudent})
		w := httptest.NewRecorder()
		httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetAllUsers), db).ServeHTTP(w, req.WithContext(ctx))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}

func TestGetUserByID_RoleVisibility(t *testing.T) {
	us := mock_service.NewMockUserService(gomock.NewController(t))
	route := routes.NewUserRoute(us)
	for name, tc := range map[string]struct {
		viewer  schemas.User
		visible bool
	}{
		"admin":         {schemas.User{ID: 1, Role: types.UserRoleAdmin}, true},
		"own account":   {schemas.User{ID: 2, Role: types.UserRoleStudent}, true},
		"other teacher": {schemas.User{ID: 3, Role: types.UserRoleTeacher}, false},
	} {
		t.Run(name, func(t *testing.T) {
			us.EXPECT().Get(gomock.Any(), int64(2)).Return(&schemas.User{ID: 2, Role: types.UserRoleStudent, CreatedAt: time.Now()}, nil).Times(1)
			req := SetPathValue(httptest.NewRequest(http.MethodGet, "/2", nil), "id", "2")
			req = req.WithContext(context.WithValue(req.Context(), httputils.UserKey, tc.viewer))
			w := httptest.NewRecorder()
			httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetUserByID), &testutils.MockDatabase{}).ServeHTTP(w, req)
			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, tc.visible, strings.Contains(w.Body.String(), `"role"`))
			assert.Equal(t, tc.visible, strings.Contains(w.Body.String(), `"createdAt"`))
		})
	}
}

func TestGetUserByID(t *testing.T) {
	// Setup
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	us := mock_service.NewMockUserService(ctrl)
	route := routes.NewUserRoute(us)
	db := &testutils.MockDatabase{}

	t.Run("Accept only GET", func(t *testing.T) {
		methods := []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
			handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetUserByID), db)
			server := httptest.NewServer(handler)
			defer server.Close()

			req, err := http.NewRequest(method, server.URL, nil)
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

	t.Run("Empty user ID", func(t *testing.T) {
		handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetUserByID), db)
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "UserID cannot be empty")
	})

	t.Run("Invalid user ID", func(t *testing.T) {
		handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetUserByID), db)
		req := httptest.NewRequest(http.MethodGet, "/abc", nil)
		req = SetPathValue(req, "id", "abc")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "Invalid userID")
	})

	t.Run("User not found", func(t *testing.T) {
		handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetUserByID), db)
		req := httptest.NewRequest(http.MethodGet, "/999", nil)
		req = SetPathValue(req, "id", "999")
		req = req.WithContext(context.WithValue(req.Context(), httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleTeacher}))
		w := httptest.NewRecorder()

		us.EXPECT().Get(gomock.Any(), int64(999)).Return(nil, errors.ErrUserNotFound).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Contains(t, w.Body.String(), "User not found")
	})

	t.Run("Internal server error", func(t *testing.T) {
		handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetUserByID), db)
		req := httptest.NewRequest(http.MethodGet, "/1", nil)
		req = SetPathValue(req, "id", "1")
		req = req.WithContext(context.WithValue(req.Context(), httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleTeacher}))
		w := httptest.NewRecorder()

		us.EXPECT().Get(gomock.Any(), int64(1)).Return(nil, gorm.ErrInvalidDB).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.Contains(t, w.Body.String(), "Internal server error")
	})

	t.Run("Success", func(t *testing.T) {
		handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetUserByID), db)
		req := httptest.NewRequest(http.MethodGet, "/1", nil)
		req = SetPathValue(req, "id", "1")
		req = req.WithContext(context.WithValue(req.Context(), httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleTeacher}))
		w := httptest.NewRecorder()

		expectedUser := &schemas.User{
			ID:      1,
			Name:    "Test",
			Surname: testSurname,
			Email:   testUserEmail,
			Role:    types.UserRoleStudent,
		}

		us.EXPECT().Get(gomock.Any(), int64(1)).Return(expectedUser, nil).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		response := &httputils.APIResponse[schemas.User]{}
		err := json.Unmarshal(w.Body.Bytes(), response)
		require.NoError(t, err)
		assert.Equal(t, expectedUser, &response.Data)
	})

	t.Run("Students can only get themselves", func(t *testing.T) {
		us.EXPECT().Get(gomock.Any(), int64(1)).Return(&schemas.User{ID: 1}, nil).Times(1)
		for id, want := range map[string]int{"1": http.StatusOK, "2": http.StatusForbidden} {
			req := SetPathValue(httptest.NewRequest(http.MethodGet, "/"+id, nil), "id", id)
			ctx := context.WithValue(req.Context(), httputils.UserKey, schemas.User{ID: 1, Role: types.UserRoleStudent})
			w := httptest.NewRecorder()
			httputils.MockDatabaseMiddleware(http.HandlerFunc(route.GetUserByID), db).ServeHTTP(w, req.WithContext(ctx))
			assert.Equal(t, want, w.Code, "user %s", id)
		}
	})
}

func TestEditUser(t *testing.T) {
	// Setup
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	us := mock_service.NewMockUserService(ctrl)
	route := routes.NewUserRoute(us)
	db := &testutils.MockDatabase{}

	currentUser := schemas.User{
		ID:      1,
		Name:    "Current",
		Surname: testSurname,
		Email:   "current@email.com",
		Role:    types.UserRoleAdmin,
	}

	t.Run("Accept only PATCH", func(t *testing.T) {
		methods := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete}

		for _, method := range methods {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
				ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
				route.EditUser(w, r.WithContext(ctx))
			})
			server := httptest.NewServer(handler)
			defer server.Close()

			req, err := http.NewRequest(method, server.URL, nil)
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

	t.Run("Invalid user ID", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.EditUser(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserEdit{Name: stringPtr("NewName")}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/abc", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "abc")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "Invalid userID")
	})

	t.Run("Invalid request body", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.EditUser(w, r.WithContext(ctx))
		})
		req := httptest.NewRequest(http.MethodPatch, "/1", bytes.NewBufferString("invalid json"))
		req = SetPathValue(req, "id", "1")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), httputils.InvalidRequestBodyMessage)
	})

	t.Run("User not found", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.EditUser(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserEdit{Name: stringPtr("NewName")}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/999", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "999")
		w := httptest.NewRecorder()

		us.EXPECT().Edit(gomock.Any(), currentUser, int64(999), gomock.Any()).Return(errors.ErrUserNotFound).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Contains(t, w.Body.String(), "User not found")
	})

	t.Run("Not authorized", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.EditUser(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserEdit{Name: stringPtr("NewName")}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/2", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "2")
		w := httptest.NewRecorder()

		us.EXPECT().Edit(gomock.Any(), currentUser, int64(2), gomock.Any()).Return(errors.ErrForbidden).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Contains(t, w.Body.String(), "Not authorized to perform this action")
	})

	t.Run("Not allowed", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.EditUser(w, r.WithContext(ctx))
		})
		role := types.UserRoleAdmin
		reqBody := schemas.UserEdit{Role: &role}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/2", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "2")
		w := httptest.NewRecorder()

		us.EXPECT().Edit(gomock.Any(), currentUser, int64(2), gomock.Any()).Return(errors.ErrNotAllowed).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Contains(t, w.Body.String(), "Not allowed to perform this action")
	})

	t.Run("Internal server error", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.EditUser(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserEdit{Name: stringPtr("NewName")}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/1", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "1")
		w := httptest.NewRecorder()

		us.EXPECT().Edit(gomock.Any(), currentUser, int64(1), gomock.Any()).Return(gorm.ErrInvalidDB).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.Contains(t, w.Body.String(), "Internal server error")
	})

	t.Run("Success", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.EditUser(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserEdit{Name: stringPtr("NewName")}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/1", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "1")
		w := httptest.NewRecorder()

		us.EXPECT().Edit(gomock.Any(), currentUser, int64(1), gomock.Any()).Return(nil).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		resp := &httputils.APIResponse[httputils.MessageResponse]{}
		err := json.Unmarshal(w.Body.Bytes(), resp)
		require.NoError(t, err)
		assert.Equal(t, *httputils.NewMessageResponse("Update successful"), resp.Data)
	})
}

func TestChangePassword(t *testing.T) {
	// Setup
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	us := mock_service.NewMockUserService(ctrl)
	route := routes.NewUserRoute(us)
	db := &testutils.MockDatabase{}

	currentUser := schemas.User{
		ID:      1,
		Name:    "Current",
		Surname: testSurname,
		Email:   "current@email.com",
		Role:    types.UserRoleAdmin,
	}

	t.Run("Accept only PATCH", func(t *testing.T) {
		methods := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete}

		for _, method := range methods {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
				ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
				route.ChangePassword(w, r.WithContext(ctx))
			})
			server := httptest.NewServer(handler)
			defer server.Close()

			req, err := http.NewRequest(method, server.URL, nil)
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

	t.Run("Empty user ID", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserChangePassword{
			OldPassword:        oldPass,
			NewPassword:        newPass,
			NewPasswordConfirm: newPass,
		}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/password", bytes.NewBuffer(jsonBody))
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "UserID cannot be empty")
	})

	t.Run("Invalid user ID", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserChangePassword{
			OldPassword:        oldPass,
			NewPassword:        newPass,
			NewPasswordConfirm: newPass,
		}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/abc/password", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "abc")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "Invalid userID")
	})

	t.Run("Invalid request body", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		req := httptest.NewRequest(http.MethodPatch, "/1/password", bytes.NewBufferString("invalid json"))
		req = SetPathValue(req, "id", "1")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), httputils.InvalidRequestBodyMessage)
	})

	t.Run("User not found", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserChangePassword{
			OldPassword:        oldPass,
			NewPassword:        newPass,
			NewPasswordConfirm: newPass,
		}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/999/password", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "999")
		w := httptest.NewRecorder()

		us.EXPECT().ChangePassword(gomock.Any(), currentUser, int64(999), gomock.Any()).Return(errors.ErrUserNotFound).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Contains(t, w.Body.String(), "User not found")
	})

	t.Run("Not authorized", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserChangePassword{
			OldPassword:        oldPass,
			NewPassword:        newPass,
			NewPasswordConfirm: newPass,
		}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/2/password", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "2")
		w := httptest.NewRecorder()

		us.EXPECT().ChangePassword(gomock.Any(), currentUser, int64(2), gomock.Any()).Return(errors.ErrForbidden).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Contains(t, w.Body.String(), "Not authorized to perform this action")
	})

	t.Run("Not allowed", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserChangePassword{
			OldPassword:        oldPass,
			NewPassword:        newPass,
			NewPasswordConfirm: newPass,
		}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/2/password", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "2")
		w := httptest.NewRecorder()

		us.EXPECT().ChangePassword(gomock.Any(), currentUser, int64(2), gomock.Any()).Return(errors.ErrNotAllowed).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Contains(t, w.Body.String(), "Not allowed to perform this action")
	})

	t.Run("Invalid credentials", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserChangePassword{
			OldPassword:        "WrongOldPass123!",
			NewPassword:        newPass,
			NewPasswordConfirm: newPass,
		}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/1/password", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "1")
		w := httptest.NewRecorder()

		us.EXPECT().ChangePassword(gomock.Any(), currentUser, int64(1), gomock.Any()).Return(errors.ErrInvalidCredentials).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Contains(t, w.Body.String(), "Invalid credentials")
	})

	t.Run("Invalid data - passwords don't match", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserChangePassword{
			OldPassword:        oldPass,
			NewPassword:        newPass,
			NewPasswordConfirm: newPass,
		}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/1/password", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "1")
		w := httptest.NewRecorder()

		us.EXPECT().ChangePassword(gomock.Any(), currentUser, int64(1), gomock.Any()).Return(errors.ErrInvalidData).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "Invalid data")
	})

	t.Run("Internal server error", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserChangePassword{
			OldPassword:        oldPass,
			NewPassword:        newPass,
			NewPasswordConfirm: newPass,
		}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/1/password", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "1")
		w := httptest.NewRecorder()

		us.EXPECT().ChangePassword(gomock.Any(), currentUser, int64(1), gomock.Any()).Return(gorm.ErrInvalidDB).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.Contains(t, w.Body.String(), "Internal server error")
	})

	t.Run("Success", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.DatabaseKey, db)
			ctx = context.WithValue(ctx, httputils.UserKey, currentUser)
			route.ChangePassword(w, r.WithContext(ctx))
		})
		reqBody := schemas.UserChangePassword{
			OldPassword:        oldPass,
			NewPassword:        newPass,
			NewPasswordConfirm: newPass,
		}
		jsonBody, _ := json.Marshal(reqBody)
		req := httptest.NewRequest(http.MethodPatch, "/1/password", bytes.NewBuffer(jsonBody))
		req = SetPathValue(req, "id", "1")
		w := httptest.NewRecorder()

		us.EXPECT().ChangePassword(gomock.Any(), currentUser, int64(1), gomock.Any()).Return(nil).Times(1)

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Password changed successfully")
	})
}

// Helper function
func TestGetMe(t *testing.T) {
	// Setup
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	us := mock_service.NewMockUserService(ctrl)
	route := routes.NewUserRoute(us)

	currentUser := schemas.User{
		ID:      1,
		Name:    "John",
		Surname: "Doe",
		Email:   "john.doe@example.com",
		Role:    types.UserRoleStudent,
	}

	t.Run("Accept only GET", func(t *testing.T) {
		methods := []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := context.WithValue(r.Context(), httputils.UserKey, currentUser)
				route.GetMe(w, r.WithContext(ctx))
			})

			req := httptest.NewRequest(method, "/user/me", nil)
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			assert.Equal(t, http.StatusMethodNotAllowed, w.Code)

			var response httputils.APIError
			err := json.Unmarshal(w.Body.Bytes(), &response)
			require.NoError(t, err)
			assert.Equal(t, "Method not allowed", response.Data.Message)
		}
	})

	t.Run("Success - Return current user", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.UserKey, currentUser)
			route.GetMe(w, r.WithContext(ctx))
		})

		req := httptest.NewRequest(http.MethodGet, "/user/me", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response httputils.APIResponse[schemas.User]
		err := json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)
		assert.True(t, response.Ok)
		assert.Equal(t, currentUser, response.Data)
	})

	t.Run("Success - Different user role", func(t *testing.T) {
		adminUser := schemas.User{
			ID:      2,
			Name:    "Admin",
			Surname: testSurname,
			Email:   "admin@example.com",
			Role:    types.UserRoleAdmin,
		}

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), httputils.UserKey, adminUser)
			route.GetMe(w, r.WithContext(ctx))
		})

		req := httptest.NewRequest(http.MethodGet, "/user/me", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response httputils.APIResponse[schemas.User]
		err := json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)
		assert.True(t, response.Ok)
		assert.Equal(t, adminUser, response.Data)
		assert.Equal(t, types.UserRoleAdmin, response.Data.Role)
	})

	// TODO: rething this test. It is good to have it, but overall it relies on correct application of
	// panic middleware. That is that panic is handled correctly
	t.Run("Error - User context missing", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Don't set user context at all
			route.GetMe(w, r)
		})

		req := httptest.NewRequest(http.MethodGet, "/user/me", nil)
		w := httptest.NewRecorder()

		defer func() {
			if r := recover(); r == nil {
				t.Errorf("The code did not panic, when it was expected to")
			}
		}()

		handler.ServeHTTP(w, req)
	})

	t.Run("Error - User context wrong type", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Set user context with wrong type (string instead of schemas.User)
			ctx := context.WithValue(r.Context(), httputils.UserKey, "invalid_user_data")
			route.GetMe(w, r.WithContext(ctx))
		})

		req := httptest.NewRequest(http.MethodGet, "/user/me", nil)
		w := httptest.NewRecorder()

		defer func() {
			if r := recover(); r == nil {
				t.Errorf("The code did not panic, when it was expected to")
			}
		}()

		handler.ServeHTTP(w, req)
	})
}

func stringPtr(s string) *string {
	return &s
}

func SetPathValue(r *http.Request, name, value string) *http.Request {
	r = mux.SetURLVars(r, map[string]string{name: value})
	return r
}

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
