package errors_test

import (
	stderrors "errors"
	"fmt"
	"testing"

	"github.com/mini-maxit/backend/package/errors"
	"github.com/stretchr/testify/assert"
)

func TestServiceError(t *testing.T) {
	assert.Equal(t, "Task not found", errors.ErrTaskNotFound.Error())

	cause := stderrors.New("connection reset")
	wrapped := &errors.ServiceError{Code: errors.CodeDatabaseConnection, Message: "Database connection error", Err: cause}
	assert.Equal(t, "Database connection error: connection reset", wrapped.Error())
	assert.Same(t, cause, stderrors.Unwrap(wrapped))
	assert.True(t, errors.Is(wrapped, cause))
}

func TestAsServiceError(t *testing.T) {
	err := fmt.Errorf("loading task: %w", errors.ErrTaskNotFound)

	var se *errors.ServiceError
	assert.True(t, errors.AsServiceError(err, &se))
	assert.Equal(t, errors.CodeTaskNotFound, se.Code)
	assert.True(t, errors.Is(err, errors.ErrTaskNotFound))
	assert.False(t, errors.Is(err, errors.ErrUserNotFound))

	var se2 *errors.ServiceError
	assert.False(t, errors.AsServiceError(errors.New("plain"), &se2))
	assert.False(t, errors.As(errors.New("plain"), &se2))
}
