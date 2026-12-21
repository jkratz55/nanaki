package testname

type Worker struct{}

func (Worker) Retry() {}

func parseLine() {}

const maxAttempts = 3

var ErrStopped, errLate error
