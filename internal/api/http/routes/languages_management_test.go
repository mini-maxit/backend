package routes_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/mini-maxit/backend/internal/api/http/httputils"
	"github.com/mini-maxit/backend/internal/api/http/routes"
	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// asRole runs the handler as a signed-in user with the given role.
func asRole(role types.UserRole, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next(w, r.WithContext(context.WithValue(r.Context(), httputils.UserKey, schemas.User{ID: 1, Role: role})))
	})
}

func TestLanguagesManagement_AdminOnly(t *testing.T) {
	for _, role := range []types.UserRole{types.UserRoleStudent, types.UserRoleTeacher} {
		for _, method := range []string{http.MethodGet, http.MethodPatch} {
			t.Run(string(role)+" "+method, func(t *testing.T) {
				// The service mock expects no calls.
				route := routes.NewLanguagesManagementRoute(mock_service.NewMockLanguageService(gomock.NewController(t)))
				handler := route.GetAllLanguages
				if method == http.MethodPatch {
					handler = route.ToggleLanguageVisibility
				}
				req := mux.SetURLVars(httptest.NewRequest(method, "/languages/3", nil), map[string]string{"id": "3"})
				w := httptest.NewRecorder()
				httputils.MockDatabaseMiddleware(asRole(role, handler), &testutils.MockDatabase{}).ServeHTTP(w, req)
				assert.Equal(t, http.StatusForbidden, w.Code)
			})
		}
	}
}

func TestLanguagesManagement_GetAllLanguages(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ls := mock_service.NewMockLanguageService(ctrl)
	route := routes.NewLanguagesManagementRoute(ls)
	db := &testutils.MockDatabase{}
	handler := httputils.MockDatabaseMiddleware(asRole(types.UserRoleAdmin, route.GetAllLanguages), db)
	server := httptest.NewServer(handler)
	defer server.Close()

	expected := []schemas.LanguageConfig{
		{ID: 1, Type: "python", Version: "3.10", FileExtension: ".py", IsDisabled: false},
		{ID: 2, Type: "CPP", Version: "20", FileExtension: ".cpp", IsDisabled: true},
	}
	ls.EXPECT().GetAll(gomock.Any()).Return(expected, nil).Times(1)

	resp, err := http.Get(server.URL)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var body httputils.APIResponse[[]schemas.LanguageConfig]
	err = json.NewDecoder(resp.Body).Decode(&body)
	require.NoError(t, err)
	assert.Len(t, body.Data, 2)
	assert.True(t, body.Data[1].IsDisabled)
}

func TestLanguagesManagement_GetAllLanguages_Error(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ls := mock_service.NewMockLanguageService(ctrl)
	route := routes.NewLanguagesManagementRoute(ls)
	db := &testutils.MockDatabase{}
	handler := httputils.MockDatabaseMiddleware(asRole(types.UserRoleAdmin, route.GetAllLanguages), db)
	server := httptest.NewServer(handler)
	defer server.Close()

	ls.EXPECT().GetAll(gomock.Any()).Return(nil, assert.AnError).Times(1)

	resp, err := http.Get(server.URL)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
}

func TestLanguagesManagement_ToggleLanguageVisibility(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ls := mock_service.NewMockLanguageService(ctrl)
	route := routes.NewLanguagesManagementRoute(ls)
	db := &testutils.MockDatabase{}
	handler := httputils.MockDatabaseMiddleware(asRole(types.UserRoleAdmin, route.ToggleLanguageVisibility), db)

	t.Run("Toggle valid language", func(t *testing.T) {
		ls.EXPECT().ToggleLanguageVisibility(gomock.Any(), int64(3)).Return(nil).Times(1)

		req := httptest.NewRequest(http.MethodPatch, "/languages/3", bytes.NewBufferString(`{}`))
		req = mux.SetURLVars(req, map[string]string{"id": "3"})
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("Invalid language ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPatch, "/languages/abc", bytes.NewBufferString(`{}`))
		req = mux.SetURLVars(req, map[string]string{"id": "abc"})
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("Missing language ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPatch, "/languages/", bytes.NewBufferString(`{}`))
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}
