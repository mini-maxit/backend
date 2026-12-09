package database

import (
	"fmt"
	"time"

	"go.uber.org/zap"
)

// ConnectRetryDelays are the waits between connection attempts: 6 attempts over ~31s.
var ConnectRetryDelays = []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}

// Retry calls fn until it succeeds, sleeping delays[i] after failed attempt i+1; it returns the last error once delays run out.
func Retry[T any](fn func() (T, error), delays []time.Duration, sleep func(time.Duration), log *zap.SugaredLogger) (T, error) {
	attempts := len(delays) + 1
	for attempt := 1; ; attempt++ {
		res, err := fn()
		if err == nil {
			return res, nil
		}
		if attempt == attempts {
			return res, fmt.Errorf("database connection failed after %d attempts: %w", attempts, err)
		}
		delay := delays[attempt-1]
		log.Warnf("Database connection attempt %d/%d failed: %v; retrying in %s", attempt, attempts, err, delay)
		sleep(delay)
	}
}
