package jobs

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
)

// NewRetention returns the job that deletes history older than the configuration
// allows. Metric samples are not its business; they go with their partitions.
func NewRetention(store *db.Store, limits config.RetentionConfig, now clock.Clock, logger *zap.Logger) Job {
	r := &retention{store: store, limits: limits, clock: now, logger: logger.Named("jobs.retention")}
	return Job{Name: "retention", Every: 24 * time.Hour, Singleton: true, Limit: time.Hour, Run: r.run}
}

type retention struct {
	store  *db.Store
	limits config.RetentionConfig
	clock  clock.Clock
	logger *zap.Logger
}

// run makes every deletion on its own, so that one that fails does not keep the
// others from happening.
func (r *retention) run(ctx context.Context) error {
	now := r.clock.Now()
	operations, operationsErr := r.store.DeleteFinishedOperations(ctx, now.Add(-r.limits.Operations))
	// Their remaining operations and change requests go with them.
	instances, instancesErr := r.store.DeleteOldInstances(ctx, now.Add(-r.limits.Audit))
	entries, entriesErr := r.store.DeleteAuditEntries(ctx, now.Add(-r.limits.Audit))
	r.logger.Info("old history deleted",
		zap.Int64("operations", operations), zap.Int64("instances", instances), zap.Int64("audit_entries", entries))
	return errors.Join(operationsErr, instancesErr, entriesErr)
}
