package metrics

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/jobs"
)

const (
	oneDay = 24 * time.Hour
	// daysAhead is for how many days after today there are partitions.
	daysAhead = 2
)

// NewPartitionJob returns the job that creates the partitions of the next days and drops
// those whose samples are all older than retention.
func NewPartitionJob(store *db.Store, retention time.Duration, now clock.Clock, logger *zap.Logger) jobs.Job {
	j := &partitionJob{partitions: db.NewMetricPartitions(store), retention: retention, clock: now, logger: logger.Named("jobs.partitions")}
	return jobs.Job{Name: "metric-partitions", Every: time.Hour, Singleton: true, Limit: 10 * time.Minute, Run: j.run}
}

type partitionJob struct {
	partitions *db.MetricPartitions
	retention  time.Duration
	clock      clock.Clock
	logger     *zap.Logger
}

func (j *partitionJob) run(ctx context.Context) error {
	now := j.clock.Now()
	var days []time.Time
	for ahead := range daysAhead + 1 {
		days = append(days, now.Add(time.Duration(ahead)*oneDay))
	}
	created, createErr := j.partitions.Create(ctx, days...)
	// Not being able to create any is no reason to keep the old ones.
	dropped, dropErr := j.partitions.DropBefore(ctx, now.Add(-j.retention))
	if len(created)+len(dropped) > 0 {
		j.logger.Info("metric partitions changed", zap.Strings("created", created), zap.Strings("dropped", dropped))
	}
	return errors.Join(createErr, dropErr)
}
