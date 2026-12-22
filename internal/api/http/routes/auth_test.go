package routes_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/mini-maxit/backend/internal/api/http/httputils"
	"github.com/mini-maxit/backend/internal/api/http/routes"
	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/errors"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"
)

const refreshTokenCookieName = "refresh_token"

func TestLogin(t *testing.T) {
	// Setup
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	us := mock_service.NewMockUserService(ctrl)
	as := mock_service.NewMockAuthService(ctrl)
	route := routes.NewAuthRoute(us, as, "/auth/refresh", false)
	db := &testutils.MockDatabase{}
	handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.Login), db)
	server := httptest.NewServer(handler)
	defer server.Close()

	t.Run("Accept only post", func(t *testing.T) {
		methods := []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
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

	t.Run("Invalid request body", func(t *testing.T) {
		// Test malformed JSON that triggers non-validation errors
		invalidBodies := []string{
			`{"email": "test@email.com", "password": "password", "extra": "field"}`, // extra field
			`{"email": "test@email.com", "password": "password"}{"extra": "json"}`,  // multiple JSON objects
		}

		for _, body := range invalidBodies {
			t.Logf("Testing with body: %s", body)

			resp, err := http.Post(server.URL, "application/json", strings.NewReader(body))
			if err != nil {
				t.Fatalf("Failed to make request: %v", err)
			}
			defer resp.Body.Close()

			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

			bodyBytes, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("Failed to read response body: %v", err)
			}
			bodyString := string(bodyBytes)

			assert.Contains(t, bodyString, httputils.InvalidRequestBodyMessage)
		}
	})

	t.Run("User not found", func(t *testing.T) {
		reqBody := struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}{
			Email:    "invalid@email.com",
			Password: testPassword,
		}
		jsonBody, err := json.Marshal(reqBody)
		if err != nil {
			t.Fatalf("Failed to marshal request body: %v", err)
		}

		as.EXPECT().Login(gomock.Any(), gomock.Any()).Return(nil, errors.ErrUserNotFound).Times(1)

		resp, err := http.Post(server.URL, "application/json", bytes.NewBuffer(jsonBody))
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusNotFound, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		bodyString := string(bodyBytes)

		assert.Contains(t, bodyString, "User not found")
	})

	t.Run("Invalid credentials", func(t *testing.T) {
		reqBody := struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}{
			Email:    testLoginEmail,
			Password: "invalid",
		}
		jsonBody, err := json.Marshal(reqBody)
		if err != nil {
			t.Fatalf("Failed to marshal request body: %v", err)
		}

		as.EXPECT().Login(gomock.Any(), gomock.Any()).Return(nil, errors.ErrInvalidCredentials).Times(1)

		resp, err := http.Post(server.URL, "application/json", bytes.NewBuffer(jsonBody))
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		bodyString := string(bodyBytes)

		assert.Contains(t, bodyString, "Invalid credentials")
	})

	t.Run("Internal server error", func(t *testing.T) {
		body := struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}{
			Email:    testLoginEmail,
			Password: testPassword,
		}
		jsonBody, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("Failed to marshal request body: %v", err)
		}

		as.EXPECT().Login(gomock.Any(), gomock.Any()).Return(nil, gorm.ErrInvalidDB).Times(1)

		resp, err := http.Post(server.URL, "application/json", bytes.NewBuffer(jsonBody))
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
		body := struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}{
			Email:    testUserEmail,
			Password: testPassword,
		}
		jsonBody, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("Failed to marshal request body: %v", err)
		}

		expectedTokens := &schemas.JWTTokens{
			AccessToken:  "access_token",
			RefreshToken: refreshTokenCookieName,
		}

		as.EXPECT().Login(gomock.Any(), gomock.Any()).Return(expectedTokens, nil).Times(1)

		resp, err := http.Post(server.URL, "application/json", bytes.NewBuffer(jsonBody))
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		response := &httputils.APIResponse[routes.AuthResponse]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)
		assert.IsType(t, routes.AuthResponse{}, response.Data)

		// Check that refresh token cookie is set
		cookies := resp.Cookies()
		var refreshTokenCookie *http.Cookie
		for _, cookie := range cookies {
			if cookie.Name == refreshTokenCookieName {
				refreshTokenCookie = cookie
				break
			}
		}
		assert.NotNil(t, refreshTokenCookie)
		assert.Equal(t, expectedTokens.RefreshToken, refreshTokenCookie.Value)
	})
}

func TestRegister(t *testing.T) {
	// Setup
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	us := mock_service.NewMockUserService(ctrl)
	as := mock_service.NewMockAuthService(ctrl)
	route := routes.NewAuthRoute(us, as, "/auth/refresh", false)
	db := &testutils.MockDatabase{}
	handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.Register), db)
	server := httptest.NewServer(handler)
	defer server.Close()

	correctRequest := schemas.UserRegisterRequest{
		Name:            "name",
		Surname:         "surname",
		Email:           testLoginEmail,
		Password:        "HardPassowrd123!",
		ConfirmPassword: "HardPassowrd123!",
	}

	t.Run("Accept only post", func(t *testing.T) {
		methods := []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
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

	t.Run("Invalid request body", func(t *testing.T) {
		// Test malformed JSON that triggers non-validation errors
		invalidBodies := []string{
			`{"name": "test", "surname": "user", "email": "test@email.com", "password": "password", "confirmPassword": "password", "extra": "field"}`, // extra field
			`{"name": "test", "surname": "user", "email": "test@email.com", "password": "password", "confirmPassword": "password"}{"extra": "json"}`,  // multiple JSON objects
		}

		for _, body := range invalidBodies {
			t.Logf("Testing with body: %s", body)

			resp, err := http.Post(server.URL, "application/json", strings.NewReader(body))
			if err != nil {
				t.Fatalf("Failed to make request: %v", err)
			}
			defer resp.Body.Close()

			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

			bodyBytes, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("Failed to read response body: %v", err)
			}
			bodyString := string(bodyBytes)

			assert.Contains(t, bodyString, httputils.InvalidRequestBodyMessage)
		}
	})

	t.Run("User already exists", func(t *testing.T) {
		as.EXPECT().Register(gomock.Any(), gomock.Any()).Return(nil, errors.ErrUserAlreadyExists).Times(1)

		jsonBody, err := json.Marshal(correctRequest)
		if err != nil {
			t.Fatalf("Failed to marshal request body: %v", err)
		}
		resp, err := http.Post(server.URL, "application/json", bytes.NewBuffer(jsonBody))
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusConflict, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		bodyString := string(bodyBytes)

		assert.Contains(t, bodyString, "User already exists")
	})

	t.Run("Internal server error", func(t *testing.T) {
		as.EXPECT().Register(gomock.Any(), gomock.Any()).Return(nil, gorm.ErrInvalidDB).Times(1)

		jsonBody, err := json.Marshal(correctRequest)
		if err != nil {
			t.Fatalf("Failed to marshal request body: %v", err)
		}
		resp, err := http.Post(server.URL, "application/json", bytes.NewBuffer(jsonBody))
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
		expectedTokens := &schemas.JWTTokens{
			AccessToken:  "access_token",
			RefreshToken: refreshTokenCookieName,
		}

		as.EXPECT().Register(gomock.Any(), gomock.Any()).Return(expectedTokens, nil).Times(1)

		jsonBody, err := json.Marshal(correctRequest)
		if err != nil {
			t.Fatalf("Failed to marshal request body: %v", err)
		}
		resp, err := http.Post(server.URL, "application/json", bytes.NewBuffer(jsonBody))
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		response := &httputils.APIResponse[routes.AuthResponse]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)

		assert.IsType(t, routes.AuthResponse{}, response.Data)

		// Check that refresh token cookie is set
		cookies := resp.Cookies()
		var refreshTokenCookie *http.Cookie
		for _, cookie := range cookies {
			if cookie.Name == refreshTokenCookieName {
				refreshTokenCookie = cookie
				break
			}
		}
		assert.NotNil(t, refreshTokenCookie)
		assert.Equal(t, refreshTokenCookieName, refreshTokenCookie.Value)
	})
}

func TestRefreshToken(t *testing.T) {
	// Setup
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	us := mock_service.NewMockUserService(ctrl)
	as := mock_service.NewMockAuthService(ctrl)
	route := routes.NewAuthRoute(us, as, "/auth/refresh", false)
	db := &testutils.MockDatabase{}
	handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.RefreshToken), db)
	server := httptest.NewServer(handler)
	defer server.Close()

	t.Run("Accept only post", func(t *testing.T) {
		methods := []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodPatch}

		for _, method := range methods {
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

	t.Run("Missing refresh token cookie", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodPost, server.URL, nil)
		if err != nil {
			t.Fatalf("Failed to create request: %v", err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		bodyString := string(bodyBytes)
		assert.Contains(t, bodyString, "Refresh token cookie not found")
	})

	t.Run("Invalid token", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodPost, server.URL, nil)
		if err != nil {
			t.Fatalf("Failed to create request: %v", err)
		}

		// Add refresh token cookie
		req.AddCookie(&http.Cookie{
			Name:  refreshTokenCookieName,
			Value: "invalid_refresh_token",
		})

		as.EXPECT().RefreshTokens(gomock.Any(), gomock.Any()).Return(nil, errors.ErrInvalidToken).Times(1)

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		bodyString := string(bodyBytes)

		assert.Contains(t, bodyString, "Invalid token")
	})

	t.Run("Internal server error", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodPost, server.URL, nil)
		if err != nil {
			t.Fatalf("Failed to create request: %v", err)
		}

		// Add refresh token cookie
		req.AddCookie(&http.Cookie{
			Name:  refreshTokenCookieName,
			Value: "valid_refresh_token",
		})

		as.EXPECT().RefreshTokens(gomock.Any(), gomock.Any()).Return(nil, gorm.ErrInvalidDB).Times(1)

		resp, err := http.DefaultClient.Do(req)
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
		expectedTokens := &schemas.JWTTokens{
			AccessToken:  "new_access_token",
			RefreshToken: "new_refresh_token",
		}

		as.EXPECT().RefreshTokens(gomock.Any(), gomock.Any()).Return(expectedTokens, nil).Times(1)

		req, err := http.NewRequest(http.MethodPost, server.URL, nil)
		if err != nil {
			t.Fatalf("Failed to create request: %v", err)
		}

		// Add refresh token cookie
		req.AddCookie(&http.Cookie{
			Name:  refreshTokenCookieName,
			Value: "valid_refresh_token",
		})

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Failed to make request: %v", err)
		}
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read response body: %v", err)
		}
		response := &httputils.APIResponse[routes.AuthResponse]{}
		err = json.Unmarshal(bodyBytes, response)
		require.NoError(t, err)

		assert.IsType(t, routes.AuthResponse{}, response.Data)
		assert.Equal(t, "new_access_token", response.Data.AccessToken)

		// Check that new refresh token cookie is set
		cookies := resp.Cookies()
		var refreshTokenCookie *http.Cookie
		for _, cookie := range cookies {
			if cookie.Name == refreshTokenCookieName {
				refreshTokenCookie = cookie
				break
			}
		}
		assert.NotNil(t, refreshTokenCookie)
		assert.Equal(t, "new_refresh_token", refreshTokenCookie.Value)
	})
}

func TestRefreshTokenCookieSecureFlag(t *testing.T) {
	testCases := []struct {
		name          string
		cookieSecure  bool
		expectedValue bool
	}{
		{"Secure enabled", true, true},
		{"Secure disabled", false, false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			us := mock_service.NewMockUserService(ctrl)
			as := mock_service.NewMockAuthService(ctrl)
			route := routes.NewAuthRoute(us, as, "/auth/refresh", tc.cookieSecure)

			tokens := &schemas.JWTTokens{AccessToken: "access", RefreshToken: "refresh"}
			as.EXPECT().Login(gomock.Any(), gomock.Any()).Return(tokens, nil)

			db := &testutils.MockDatabase{}
			handler := httputils.MockDatabaseMiddleware(http.HandlerFunc(route.Login), db)
			server := httptest.NewServer(handler)
			defer server.Close()

			resp, err := http.Post(server.URL, "application/json", strings.NewReader(`{"email":"a@b.c","password":"password"}`))
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusOK, resp.StatusCode)

			cookies := resp.Cookies()
			var refreshTokenCookie *http.Cookie
			for _, cookie := range cookies {
				if cookie.Name == refreshTokenCookieName {
					refreshTokenCookie = cookie
					break
				}
			}
			require.NotNil(t, refreshTokenCookie)
			assert.Equal(t, tc.expectedValue, refreshTokenCookie.Secure, "cookie Secure flag")
		})
	}
}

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
