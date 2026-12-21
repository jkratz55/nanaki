package testname

import "testing"

func TestWorker(t *testing.T) {}

func TestWorker_RetriesOnConflict(t *testing.T) {}

func TestParseLine_Empty(t *testing.T) {}

func TestMaxAttempts(t *testing.T) {}

func TestErrLate(t *testing.T) {}

func TestRetry(t *testing.T) {} // want `TestRetry must be named after something declared in worker.go, but "Retry" is not`

func TestWorkerRetries(t *testing.T) {} // want `TestWorkerRetries must be named after something declared in worker.go, but "WorkerRetries" is not`

func TestMain(m *testing.M) {}

func newWorker() {}
