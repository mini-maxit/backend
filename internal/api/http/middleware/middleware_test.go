package middleware_test

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mini-maxit/backend/internal/api/http/httputils"
	"github.com/mini-maxit/backend/internal/api/http/middleware"
	"github.com/mini-maxit/backend/internal/database"
	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	bearerToken = "Bearer t"
)

// fakeDB records transaction calls. Its gorm instance is a dry-run handle with no
// real transaction, so Commit/Rollback on it report gorm.ErrInvalidTransaction.
type fakeDB struct {
	database.Database
	beginErr       error
	shouldRollback bool
	rolledBack     bool
	instance       *gorm.DB
}

func (f *fakeDB) NewSession() database.Database { return f }
func (f *fakeDB) BeginTransaction() error       { return f.beginErr }
func (f *fakeDB) ShouldRollback() bool          { return f.shouldRollback }
func (f *fakeDB) Rollback()                     { f.rolledBack = true; f.shouldRollback = true }
func (f *fakeDB) GetInstance() *gorm.DB         { return f.instance }

func newFakeDB(t *testing.T) *fakeDB {
	t.Helper()
	g, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=localhost dbname=unused"}),
		&gorm.Config{DryRun: true, DisableAutomaticPing: true})
	require.NoError(t, err)
	return &fakeDB{instance: g}
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body httputils.APIError
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
	return body.Data.Message
}

func TestJWTValidationMiddleware(t *testing.T) {
	user := schemas.User{ID: 3, Role: types.UserRoleStudent}

	tests := []struct {
		name       string
		header     string
		authErr    error
		callAuth   bool
		wantStatus int
		wantMsg    string
	}{
		{"missing header", "", nil, false, http.StatusUnauthorized, "Authorization header is not set, could not authorize"},
		{"not bearer", "Basic abc", nil, false, http.StatusUnauthorized, "Invalid authorization header format. Expected 'Bearer <token>'"},
		{"empty token", "Bearer ", nil, false, http.StatusUnauthorized, "Token is empty"},
		{"invalid token", bearerToken, errors.ErrInvalidToken, true, http.StatusUnauthorized, "Invalid token"},
		{"expired token", bearerToken, errors.ErrTokenExpired, true, http.StatusUnauthorized, "Token expired"},
		{"user gone", bearerToken, errors.ErrTokenUserNotFound, true, http.StatusUnauthorized, "User associated with token not found"},
		{"role changed", bearerToken, errors.ErrNotAuthorized, true, http.StatusUnauthorized, "Malformed or outdated token"},
		{"unexpected error", bearerToken, stderrors.New("db down"), true, http.StatusInternalServerError, "Failed to validate token. db down"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			js := mock_service.NewMockJWTService(ctrl)
			if tt.callAuth {
				js.EXPECT().AuthenticateToken(gomock.Any(), "t").Return(nil, tt.authErr)
			}
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("next must not be called") })

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rec := httptest.NewRecorder()
			middleware.JWTValidationMiddleware(next, &testutils.MockDatabase{}, js).ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantMsg, decodeError(t, rec))
		})
	}

	t.Run("valid token puts user and token in context", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		js := mock_service.NewMockJWTService(ctrl)
		js.EXPECT().AuthenticateToken(gomock.Any(), "good").Return(&schemas.ValidateTokenResponse{Valid: true, User: user}, nil)

		called := false
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			assert.Equal(t, user, *httputils.GetCurrentUser(r))
			assert.Equal(t, "good", r.Context().Value(httputils.TokenKey))
			w.WriteHeader(http.StatusTeapot)
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer good")
		rec := httptest.NewRecorder()
		middleware.JWTValidationMiddleware(next, &testutils.MockDatabase{}, js).ServeHTTP(rec, req)

		assert.True(t, called)
		assert.Equal(t, http.StatusTeapot, rec.Code)
	})
}

func TestRecoveryMiddleware(t *testing.T) {
	db := newFakeDB(t)
	panicking := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	handler := middleware.RecoveryMiddleware(panicking, zap.NewNop().Sugar())

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(t.Context())
	rec := httptest.NewRecorder()
	assert.NotPanics(t, func() { handler.ServeHTTP(rec, req) })
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.False(t, db.rolledBack, "no db in context means nothing to roll back")

	// With a database in the context the transaction is marked for rollback.
	withDB := middleware.DatabaseMiddleware(handler, db)
	rec = httptest.NewRecorder()
	withDB.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.True(t, db.rolledBack)

	ok := middleware.RecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}), zap.NewNop().Sugar())
	rec = httptest.NewRecorder()
	ok.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, http.StatusAccepted, rec.Code)
}

func TestQueryParamsMiddleware(t *testing.T) {
	var got map[string]any
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Context().Value(httputils.QueryParamsKey).(map[string]any)
	})
	handler := middleware.QueryParamsMiddleware(next)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?limit=5&scope=all", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 5, got["limit"])
	assert.Equal(t, 0, got["offset"])
	assert.Equal(t, "all", got["scope"])

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?limit=abc", nil))
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?a=1&a=2", nil))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestDatabaseMiddleware(t *testing.T) {
	t.Run("begin failure returns 500 without calling next", func(t *testing.T) {
		db := newFakeDB(t)
		db.beginErr = stderrors.New("no conn")
		next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("next must not be called") })
		rec := httptest.NewRecorder()
		middleware.DatabaseMiddleware(next, db).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.Contains(t, decodeError(t, rec), "no conn")
	})

	t.Run("session is injected and rollback skips commit", func(t *testing.T) {
		db := newFakeDB(t)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Same(t, db, httputils.GetDatabase(r))
			httputils.GetDatabase(r).Rollback()
			w.WriteHeader(http.StatusConflict)
		})
		rec := httptest.NewRecorder()
		middleware.DatabaseMiddleware(next, db).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Empty(t, rec.Body.String(), "no commit error is written on the rollback path")
	})

	t.Run("commit failure is reported", func(t *testing.T) {
		db := newFakeDB(t) // dry-run handle: Commit fails with ErrInvalidTransaction
		next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
		rec := httptest.NewRecorder()
		middleware.DatabaseMiddleware(next, db).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Contains(t, rec.Body.String(), "Failed to commit transaction")
	})
}

func TestLoggingMiddleware(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })
	rec := httptest.NewRecorder()
	middleware.LoggingMiddleware(next, zap.NewNop().Sugar()).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/x", nil))
	assert.Equal(t, http.StatusCreated, rec.Code, "status passes through the wrapper")

	w := &middleware.ResponseWriterWrapper{ResponseWriter: httptest.NewRecorder()}
	w.WriteHeader(http.StatusNoContent)
	assert.Equal(t, http.StatusNoContent, w.StatusCode())
}
