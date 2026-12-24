package gitops

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

const (
	// A replica that crashes keeps its change request for this long.
	lease = 2 * time.Minute
	// Work on a change request ends well before the lease does, so that no two replicas
	// ever work on the same one.
	passTimeout = 100 * time.Second

	releaseTimeout = 10 * time.Second
	minBackoff     = 5 * time.Second
	maxBackoff     = 5 * time.Minute
	// The first access to the repository clones it, which may take longer than a lease.
	warmUpInterval = time.Minute
)

// WorkerSettings configure a Worker.
type WorkerSettings struct {
	ReplicaID    string
	BasePath     string        // of the clusters' directories in the fleet repository
	PortalURL    string        // as users see it
	Reviewers    []string      // of pull requests that need approval, by the names they sign in with
	PollInterval time.Duration // between looks at a pull request
}

// Worker carries out change requests (SPEC §13.6.5). Nothing else in the Portal writes to
// the fleet repository. Every replica has one, and they share the work by means of leases.
type Worker struct {
	settings WorkerSettings
	store    *db.Store
	repo     Repo
	pulls    PullRequests
	policy   authz.Policy
	clock    clock.Clock
	metrics  *metrics
	logger   *zap.Logger

	isWarm     bool
	nextWarmUp time.Time
}

// NewWorker returns a Worker. policy decides whose approval on the Git host counts.
func NewWorker(
	settings WorkerSettings, store *db.Store, repo Repo, pulls PullRequests, policy authz.Policy, clock clock.Clock,
	registerer prometheus.Registerer, logger *zap.Logger,
) *Worker {
	return &Worker{
		settings: settings, store: store, repo: repo, pulls: pulls, policy: policy, clock: clock, metrics: newMetrics(registerer),
		logger: logger.Named("gitops.worker"),
	}
}

// Run handles change requests until none is due. It is meant to be called again and again,
// by one goroutine.
func (w *Worker) Run(ctx context.Context) error {
	w.warmUp(ctx)
	for {
		change, err := w.store.ClaimChangeRequest(ctx, dbgen.ClaimChangeRequestParams{
			LockedBy: w.settings.ReplicaID, LeaseSeconds: lease.Seconds(),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return fmt.Errorf("claim a change request: %w", err)
		}
		if err := w.work(ctx, change); err != nil {
			return err
		}
	}
	counts, err := w.store.CountChangesInProgress(ctx)
	if err != nil {
		return fmt.Errorf("count change requests: %w", err)
	}
	w.metrics.count(counts)
	return nil
}

// warmUp clones the repository while no change request is claimed. Without that, a large
// one would never be cloned within the time of a lease.
func (w *Worker) warmUp(ctx context.Context) {
	if w.isWarm || w.clock.Now().Before(w.nextWarmUp) {
		return
	}
	if _, err := w.repo.Sync(ctx); err != nil {
		w.nextWarmUp = w.clock.Now().Add(warmUpInterval)
		w.logger.Warn("fleet repository not available", zap.Error(err))
		return
	}
	w.isWarm = true
}

// work handles a claimed change request once, and releases it. Its error is about the
// database, and not about the change request.
func (w *Worker) work(ctx context.Context, change dbgen.ChangeRequest) error {
	pause, failed := w.attempt(ctx, change)
	release := dbgen.ReleaseChangeRequestParams{ID: change.ID, LockedBy: w.settings.ReplicaID, PauseSeconds: pause.Seconds()}
	switch {
	case failed == nil, errors.Is(failed, errLost):
	case ctx.Err() != nil:
		release.Attempts, release.Error = change.Attempts, change.Error // The Portal is stopping. That is nobody's fault.
	default:
		if errors.Is(failed, context.DeadlineExceeded) {
			w.isWarm = false // It may be that the clone is made anew.
		}
		backoff := backoff(change.Attempts)
		release.Attempts, release.Error, release.PauseSeconds = change.Attempts+1, new(failed.Error()), backoff.Seconds()
		w.logger.Warn("change request not handled; trying again", logging.ChangeID(change.ID), zap.String("status", change.Status),
			zap.Int32("attempt", change.Attempts+1), zap.Duration("pause_seconds", backoff), zap.Error(failed))
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	if err := w.store.ReleaseChangeRequest(ctx, release); err != nil {
		return fmt.Errorf("release a change request: %w", err)
	}
	return nil
}

func backoff(attempts int32) time.Duration {
	pause := minBackoff
	for range attempts {
		if pause *= 2; pause >= maxBackoff {
			return maxBackoff
		}
	}
	return pause
}

// attempt does what the status of a change request calls for. It returns when to look at
// it again.
func (w *Worker) attempt(ctx context.Context, change dbgen.ChangeRequest) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, passTimeout)
	defer cancel()
	t, err := newTask(ctx, w, change)
	if err != nil {
		return 0, err
	}
	pause, err := t.run(ctx)
	if reason, isFinal := errors.AsType[failure](err); isFinal {
		return 0, t.enter(ctx, StatusFailed, func(next *dbgen.ChangeRequest) { next.Error = new(reason.Error()) },
			audit.Value("error", reason.Error()))
	}
	return pause, err
}
