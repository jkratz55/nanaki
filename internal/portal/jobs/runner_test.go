package jobs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest"
	"go.uber.org/zap/zaptest/observer"

	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

// lockerFunc is a Locker made of a function.
type lockerFunc func(name string) (func() error, bool, error)

func (f lockerFunc) TryLock(_ context.Context, name string) (func() error, bool, error) {
	return f(name)
}

func noop(context.Context) error { return nil }

func newRunner(t *testing.T, locker Locker, jobs ...Job) *Runner {
	t.Helper()
	runner, err := NewRunner(locker, prometheus.NewRegistry(), zaptest.NewLogger(t), jobs...)
	require.NoError(t, err)
	return runner
}

func TestNewRunner_RefusesUnusableJobs(t *testing.T) {
	for name, jobs := range map[string][]Job{
		"no name":     {{Every: time.Second, Run: noop}},
		"no interval": {{Name: "a", Run: noop}},
		"no function": {{Name: "a", Every: time.Second}},
		"same name":   {{Name: "a", Every: time.Second, Run: noop}, {Name: "a", Every: time.Second, Run: noop}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewRunner(nil, prometheus.NewRegistry(), zap.NewNop(), jobs...)
			assert.Error(t, err)
		})
	}
}

func TestRunner_Run_RepeatsUntilTheContextIsOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var runs []time.Duration
		runner := newRunner(t, nil, Job{Name: "a", Every: time.Minute, Run: func(context.Context) error {
			runs = append(runs, time.Since(start))
			time.Sleep(time.Second)
			return errors.New("does not stop the schedule")
		}})
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
		defer cancel()

		runner.Run(ctx)

		assert.Equal(t, []time.Duration{0, 61 * time.Second, 122 * time.Second}, runs, "counted from the end of a run")
		assert.InDelta(t, 3, testutil.ToFloat64(runner.metrics.runs.WithLabelValues("a", "failed")), 0)
	})
}

// If the host of the database disappears, a query waits for ever.
func TestRunner_Run_EndsWhatTakesTooLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var runs []time.Duration
		hangs := func(ctx context.Context) error {
			runs = append(runs, time.Since(start))
			<-ctx.Done()
			return ctx.Err()
		}
		core, logs := observer.New(zapcore.ErrorLevel)
		runner, err := NewRunner(nil, prometheus.NewRegistry(), zap.New(core), Job{Name: "a", Every: time.Second, Limit: 9 * time.Second, Run: hangs})
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		runner.Run(ctx)
		assert.Equal(t, []time.Duration{0, 10 * time.Second, 20 * time.Second}, runs)
		require.Equal(t, 2, logs.Len(), "the last run was interrupted by the end of the test")
		assert.Equal(t, "the job took longer than 9s: context deadline exceeded", logs.All()[0].ContextMap()["error"])
	})
}

func TestRunner_Wake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		runner := newRunner(t, nil, Job{Name: "a", Every: time.Hour, Run: func(context.Context) error {
			runs.Add(1)
			time.Sleep(time.Second)
			return nil
		}})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { runner.Run(ctx); close(done) }()
		synctest.Wait()
		require.EqualValues(t, 1, runs.Load())

		for range 3 {
			runner.Wake("a") // While it runs.
		}
		time.Sleep(time.Minute)
		assert.EqualValues(t, 2, runs.Load(), "once more, however often it was woken")

		runner.Wake("a")
		synctest.Wait()
		assert.EqualValues(t, 3, runs.Load(), "at once")
		runner.Wake("unknown")

		cancel()
		<-done
	})
}

func TestRunner_Run_SurvivesPanicAndUnlocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cause := errors.New("mistake")
		unlocked := 0
		locker := lockerFunc(func(string) (func() error, bool, error) {
			return func() error { unlocked++; return nil }, true, nil
		})
		core, logs := observer.New(zapcore.InfoLevel)
		runner, err := NewRunner(locker, prometheus.NewRegistry(), zap.New(core),
			Job{Name: "a", Every: time.Minute, Singleton: true, Run: func(context.Context) error { panic(cause) }})
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()

		runner.Run(ctx)

		assert.Equal(t, 2, unlocked)
		require.Equal(t, 2, logs.Len())
		logged := logs.All()[0].ContextMap()["error"]
		assert.Contains(t, logged, "panic: mistake")
		assert.Contains(t, logged, "runner_test.go", "the stack shows where")
	})
}

func TestRunner_RunOnce_SkipsSingletonThatRunsElsewhere(t *testing.T) {
	locker := lockerFunc(func(string) (func() error, bool, error) { return nil, false, nil })
	run := func(context.Context) error { t.Error("must not run"); return nil }
	runner := newRunner(t, locker, Job{Name: "a", Every: time.Minute, Singleton: true, Run: run})

	runner.runOnce(t.Context(), runner.jobs["a"].job)

	assert.InDelta(t, 1, testutil.ToFloat64(runner.metrics.runs.WithLabelValues("a", "skipped")), 0)
}

func TestRunner_RunOnce_FailsWithoutTheLock(t *testing.T) {
	locker := lockerFunc(func(string) (func() error, bool, error) { return nil, false, errors.New("no database") })
	run := func(context.Context) error { t.Error("must not run"); return nil }
	runner := newRunner(t, locker, Job{Name: "a", Every: time.Minute, Singleton: true, Run: run})

	runner.runOnce(t.Context(), runner.jobs["a"].job)

	assert.InDelta(t, 1, testutil.ToFloat64(runner.metrics.runs.WithLabelValues("a", "failed")), 0)
}

// If the connection returned to the pool although it may hold the lock, the job would
// never run again, on any replica (SPEC §20.2).
func TestRunner_FailedUnlockDoesNotBlockTheJob(t *testing.T) {
	url := dbtest.NewDatabase(t)
	store, other := dbtest.OpenStore(t, url), dbtest.OpenStore(t, url)
	conn, err := other.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = conn.Close(t.Context()) }()
	runs := 0
	job := Job{Name: "a", Every: time.Minute, Singleton: true, Run: func(ctx context.Context) error {
		runs++
		holders := advisoryLockHolders(ctx, t, conn)
		require.Len(t, holders, 1, "the job runs under its lock")
		if runs == 1 {
			_, err := conn.Exec(ctx, "SELECT pg_terminate_backend($1)", holders[0])
			return err
		}
		return nil
	}}
	runner := newRunner(t, db.NewLocker(store), job)
	elsewhere := newRunner(t, db.NewLocker(other), job)

	runner.runOnce(t.Context(), runner.jobs["a"].job)
	assert.Empty(t, advisoryLockHolders(t.Context(), t, conn))
	elsewhere.runOnce(t.Context(), elsewhere.jobs["a"].job)
	runner.runOnce(t.Context(), runner.jobs["a"].job)

	assert.Equal(t, 3, runs)
	assert.InDelta(t, 2, testutil.ToFloat64(runner.metrics.runs.WithLabelValues("a", "succeeded")), 0)
}

// advisoryLockHolders returns the server processes that hold a lock in the database.
func advisoryLockHolders(ctx context.Context, t *testing.T, conn *pgx.Conn) []int32 {
	t.Helper()
	rows, err := conn.Query(ctx, `SELECT pid FROM pg_locks
		WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`)
	require.NoError(t, err)
	holders, err := pgx.CollectRows(rows, pgx.RowTo[int32])
	require.NoError(t, err)
	return holders
}

// The alert compares the two, so both have to be there before a job has succeeded.
func TestRunner_Run_SaysWhenAJobLastSucceeded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start, failing := time.Now(), true
		runner, err := NewRunner(nil, prometheus.NewRegistry(), zap.NewNop(), Job{Name: "a", Every: time.Hour, Run: func(context.Context) error {
			if failing {
				return errors.New("no")
			}
			return nil
		}})
		require.NoError(t, err)
		assert.InDelta(t, 3600, testutil.ToFloat64(runner.metrics.interval.WithLabelValues("a")), 0)
		lastSuccess := func() float64 { return testutil.ToFloat64(runner.metrics.lastSuccess.WithLabelValues("a")) }
		time.Sleep(time.Hour)
		runner.runOnce(t.Context(), runner.jobs["a"].job)
		assert.InDelta(t, float64(start.Unix()), lastSuccess(), 1)
		failing = false
		runner.runOnce(t.Context(), runner.jobs["a"].job)
		assert.InDelta(t, float64(start.Add(time.Hour).Unix()), lastSuccess(), 1)
	})
}
