package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mini-maxit/backend/internal/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

var testDelays = []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}

func TestRetry_SucceedsAfterFailedAttempts(t *testing.T) {
	calls := 0
	var slept []time.Duration
	res, err := database.Retry(func() (int, error) {
		calls++
		if calls < 3 {
			return 0, errors.New("connection refused")
		}
		return 42, nil
	}, testDelays, func(d time.Duration) { slept = append(slept, d) }, zap.NewNop().Sugar())

	require.NoError(t, err)
	assert.Equal(t, 42, res)
	assert.Equal(t, 3, calls)
	assert.Equal(t, []time.Duration{1 * time.Second, 2 * time.Second}, slept)
}

func TestRetry_GivesUpAfterLastAttempt(t *testing.T) {
	calls := 0
	var slept []time.Duration
	cause := errors.New("connection refused")
	_, err := database.Retry(func() (int, error) {
		calls++
		return 0, cause
	}, testDelays, func(d time.Duration) { slept = append(slept, d) }, zap.NewNop().Sugar())

	require.ErrorIs(t, err, cause)
	assert.Contains(t, err.Error(), "after 6 attempts")
	assert.Equal(t, 6, calls)
	assert.Equal(t, testDelays, slept)
}
