package service_test

import (
	stderrors "errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	mock_repository "github.com/mini-maxit/backend/package/repository/mocks"
	"github.com/mini-maxit/backend/package/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"
)

const jwtTestSecret = "test-secret"

func newJWTTestService(t *testing.T) (service.JWTService, *mock_repository.MockUserRepository) {
	ctrl := gomock.NewController(t)
	ur := mock_repository.NewMockUserRepository(ctrl)
	return service.NewJWTService(ur, jwtTestSecret, 15*time.Minute), ur
}

func signClaims(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	require.NoError(t, err)
	return s
}

func validClaims(tokenType string) jwt.MapClaims {
	return jwt.MapClaims{
		"user_id": 1, "role": "student", "token_id": "tid", "type": tokenType,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	}
}

func TestJWTService_GenerateAndAuthenticate(t *testing.T) {
	js, ur := newJWTTestService(t)
	db := &testutils.MockDatabase{}
	user := &models.User{ID: 1, Email: "a@b.co", Role: types.UserRoleStudent}

	ur.EXPECT().Get(db, int64(1)).Return(user, nil).Times(2)

	tokens, err := js.GenerateTokens(db, 1)
	require.NoError(t, err)
	assert.NotEmpty(t, tokens.AccessToken)
	assert.NotEmpty(t, tokens.RefreshToken)
	assert.NotEqual(t, tokens.AccessToken, tokens.RefreshToken)
	assert.WithinDuration(t, time.Now().Add(15*time.Minute), tokens.ExpiresAt, 5*time.Second)

	resp, err := js.AuthenticateToken(db, tokens.AccessToken)
	require.NoError(t, err)
	assert.True(t, resp.Valid)
	assert.Equal(t, int64(1), resp.User.ID)
	assert.Equal(t, types.UserRoleStudent, resp.User.Role)
}

func TestJWTService_GenerateTokens_Errors(t *testing.T) {
	js, ur := newJWTTestService(t)
	db := &testutils.MockDatabase{}

	ur.EXPECT().Get(db, int64(1)).Return(nil, gorm.ErrRecordNotFound)
	_, err := js.GenerateTokens(db, 1)
	require.ErrorIs(t, err, errors.ErrTokenUserNotFound)

	dbErr := stderrors.New("db down")
	ur.EXPECT().Get(db, int64(2)).Return(nil, dbErr)
	_, err = js.GenerateTokens(db, 2)
	require.ErrorIs(t, err, dbErr)
}

func TestJWTService_AuthenticateToken_Rejects(t *testing.T) {
	db := &testutils.MockDatabase{}

	tests := []struct {
		name  string
		token string
		want  error
	}{
		{"garbage", "not.a.jwt", errors.ErrInvalidToken},
		{"wrong secret", signClaims(t, jwt.SigningMethodHS256, []byte("other"), validClaims("access")), errors.ErrInvalidToken},
		{"alg none", signClaims(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, validClaims("access")), errors.ErrInvalidToken},
		{"refresh token used as access", signClaims(t, jwt.SigningMethodHS256, []byte(jwtTestSecret), validClaims("refresh")), errors.ErrInvalidTokenType},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			js, _ := newJWTTestService(t) // no repository call expected
			resp, err := js.AuthenticateToken(db, tt.token)
			require.ErrorIs(t, err, tt.want)
			assert.False(t, resp.Valid)
			assert.Equal(t, service.InvalidUser, resp.User)
		})
	}
}

func TestJWTService_AuthenticateToken_ExpiredToken(t *testing.T) {
	js, _ := newJWTTestService(t)
	claims := validClaims("access")
	claims["exp"] = time.Now().Add(-time.Minute).Unix()
	_, err := js.AuthenticateToken(&testutils.MockDatabase{}, signClaims(t, jwt.SigningMethodHS256, []byte(jwtTestSecret), claims))
	require.ErrorIs(t, err, errors.ErrTokenExpired)
}

func TestJWTService_AuthenticateToken_MissingClaims(t *testing.T) {
	for _, key := range []string{"user_id", "role", "token_id", "type"} {
		t.Run(key, func(t *testing.T) {
			js, _ := newJWTTestService(t)
			claims := validClaims("access")
			delete(claims, key)
			_, err := js.AuthenticateToken(&testutils.MockDatabase{}, signClaims(t, jwt.SigningMethodHS256, []byte(jwtTestSecret), claims))
			require.ErrorIs(t, err, errors.ErrInvalidToken)
		})
	}
}

func TestJWTService_AuthenticateToken_UserChecks(t *testing.T) {
	db := &testutils.MockDatabase{}
	token := signClaims(t, jwt.SigningMethodHS256, []byte(jwtTestSecret), validClaims("access"))

	t.Run("user deleted", func(t *testing.T) {
		js, ur := newJWTTestService(t)
		ur.EXPECT().Get(db, int64(1)).Return(nil, gorm.ErrRecordNotFound)
		_, err := js.AuthenticateToken(db, token)
		require.ErrorIs(t, err, errors.ErrTokenUserNotFound)
	})

	t.Run("repository error", func(t *testing.T) {
		js, ur := newJWTTestService(t)
		dbErr := stderrors.New("db down")
		ur.EXPECT().Get(db, int64(1)).Return(nil, dbErr)
		_, err := js.AuthenticateToken(db, token)
		require.ErrorIs(t, err, dbErr)
	})

	t.Run("role changed since token was issued", func(t *testing.T) {
		js, ur := newJWTTestService(t)
		ur.EXPECT().Get(db, int64(1)).Return(&models.User{ID: 1, Role: types.UserRoleAdmin}, nil)
		resp, err := js.AuthenticateToken(db, token)
		require.ErrorIs(t, err, errors.ErrNotAuthorized)
		assert.False(t, resp.Valid)
	})
}

func TestJWTService_RefreshTokens(t *testing.T) {
	db := &testutils.MockDatabase{}

	t.Run("valid refresh token issues new pair", func(t *testing.T) {
		js, ur := newJWTTestService(t)
		ur.EXPECT().Get(db, int64(1)).Return(&models.User{ID: 1, Role: types.UserRoleStudent}, nil)
		refresh := signClaims(t, jwt.SigningMethodHS256, []byte(jwtTestSecret), validClaims("refresh"))
		tokens, err := js.RefreshTokens(db, refresh)
		require.NoError(t, err)
		assert.NotEmpty(t, tokens.AccessToken)
	})

	t.Run("access token cannot be used to refresh", func(t *testing.T) {
		js, _ := newJWTTestService(t)
		access := signClaims(t, jwt.SigningMethodHS256, []byte(jwtTestSecret), validClaims("access"))
		_, err := js.RefreshTokens(db, access)
		require.ErrorIs(t, err, errors.ErrInvalidTokenType)
	})

	t.Run("tampered refresh token", func(t *testing.T) {
		js, _ := newJWTTestService(t)
		_, err := js.RefreshTokens(db, signClaims(t, jwt.SigningMethodHS256, []byte("other"), validClaims("refresh")))
		require.ErrorIs(t, err, errors.ErrInvalidToken)
	})
}
