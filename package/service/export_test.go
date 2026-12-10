package service

import "time"

// SetWorkerStatusTimeoutForTest shortens GetStatus's wait; call the returned func to restore it.
func SetWorkerStatusTimeoutForTest(d time.Duration) func() {
	old := workerStatusTimeout
	workerStatusTimeout = d
	return func() { workerStatusTimeout = old }
}
