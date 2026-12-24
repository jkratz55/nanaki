package jobs

import (
	"cmp"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
)

// Job is work that is repeated.
type Job struct {
	Name string
	// Every is the time between the end of one run and the start of the next. The
	// first run starts at once.
	Every time.Duration
	// Singleton jobs take a lock for each run, and skip the run if another replica
	// holds it.
	Singleton bool
	// Limit is how long one run may take. The default is defaultLimit. If the host of the
	// database disappears, nothing else ends a query that waits for an answer, and the job
	// would never run again.
	Limit time.Duration
	// Run does the work once. It must return soon after the context is over.
	Run func(ctx context.Context) error
}

const defaultLimit = time.Minute

// Locker hands out locks that at most one replica holds at a time.
type Locker interface {
	// TryLock takes the lock called name if it is free, and otherwise returns false.
	TryLock(ctx context.Context, name string) (unlock func() error, locked bool, err error)
}

// Runner runs jobs on their schedule.
type Runner struct {
	locker  Locker
	metrics *metrics
	logger  *zap.Logger
	jobs    map[string]*schedule
}

// schedule is a job and the way to start it early.
type schedule struct {
	job  Job
	wake chan struct{} // holds one request; more would not change anything
}

// NewRunner returns a Runner for jobs. It starts nothing.
func NewRunner(locker Locker, registerer prometheus.Registerer, logger *zap.Logger, jobs ...Job) (*Runner, error) {
	runner := &Runner{
		locker: locker, metrics: newMetrics(registerer), logger: logger.Named("jobs"), jobs: make(map[string]*schedule),
	}
	for _, job := range jobs {
		if job.Name == "" || job.Run == nil || job.Every <= 0 {
			return nil, fmt.Errorf("job %q needs a name, an interval and something to do", job.Name)
		}
		if runner.jobs[job.Name] != nil {
			return nil, fmt.Errorf("there are two jobs called %q", job.Name)
		}
		job.Limit = cmp.Or(job.Limit, defaultLimit)
		runner.metrics.register(job)
		runner.jobs[job.Name] = &schedule{job: job, wake: make(chan struct{}, 1)}
	}
	return runner, nil
}

// Wake makes a job run as soon as possible. If it is running, it runs once more
// afterwards, because it may have missed the reason for the call.
func (r *Runner) Wake(name string) {
	scheduled := r.jobs[name]
	if scheduled == nil {
		r.logger.Error("cannot wake an unknown job", zap.String("job", name))
		return
	}
	select {
	case scheduled.wake <- struct{}{}:
	default: // Already requested.
	}
}

// Run runs the jobs until the context is over and all of them have stopped.
func (r *Runner) Run(ctx context.Context) {
	var running sync.WaitGroup
	for _, scheduled := range r.jobs {
		running.Go(func() { r.repeat(ctx, scheduled) })
	}
	running.Wait()
}

func (r *Runner) repeat(ctx context.Context, scheduled *schedule) {
	for ctx.Err() == nil {
		r.runOnce(ctx, scheduled.job)
		pause := time.NewTimer(scheduled.job.Every)
		select {
		case <-ctx.Done():
		case <-pause.C:
		case <-scheduled.wake:
		}
		pause.Stop()
	}
}

// runOnce runs a job and records how it went.
func (r *Runner) runOnce(ctx context.Context, job Job) {
	logger := r.logger.With(zap.String("job", job.Name))
	start := time.Now()
	limited, cancel := context.WithTimeoutCause(ctx, job.Limit, fmt.Errorf("the job took longer than %s", job.Limit))
	defer cancel()
	result, err := r.attempt(limited, job, logger)
	if err != nil && ctx.Err() == nil && limited.Err() != nil {
		err = fmt.Errorf("%w: %w", context.Cause(limited), err)
	}
	duration := time.Since(start)
	if err != nil && ctx.Err() != nil {
		logger.Debug("job interrupted by shutdown", zap.Error(err))
		return
	}
	r.metrics.record(job.Name, result, duration)
	switch {
	case err != nil:
		logger.Error("job failed", zap.Error(err), zap.Duration("duration_seconds", duration))
	case result == resultSkipped:
		logger.Debug("job skipped: another replica is running it")
	default:
		logger.Debug("job finished", zap.Duration("duration_seconds", duration))
	}
}

// attempt runs a job, under its lock if it is a singleton.
func (r *Runner) attempt(ctx context.Context, job Job, logger *zap.Logger) (result, error) {
	if job.Singleton {
		unlock, locked, err := r.locker.TryLock(ctx, job.Name)
		if err != nil {
			return resultFailed, err
		}
		if !locked {
			return resultSkipped, nil
		}
		defer func() {
			// Not a failure of the job. The locker has made sure that the lock is gone.
			if err := unlock(); err != nil {
				logger.Warn("job lock not released cleanly", zap.Error(err))
			}
		}()
	}
	if err := call(ctx, job); err != nil {
		return resultFailed, err
	}
	return resultSucceeded, nil
}

// call turns a panic into an error, so that a mistake in one job does not end the
// Portal.
func call(ctx context.Context, job Job) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			// The stack is that of the panic, because deferred functions run on top of it.
			err = &panicError{cause: cause, stack: zap.Stack("stack").String}
		}
	}()
	return job.Run(ctx)
}

// panicError is the error of a job that panicked.
type panicError struct {
	cause any
	stack string
}

// Error implements error.
func (e *panicError) Error() string {
	return fmt.Sprintf("panic: %v\n%s", e.cause, e.stack)
}

// Unwrap returns the cause of the panic if it is an error.
func (e *panicError) Unwrap() error {
	cause, _ := e.cause.(error)
	return cause
}
