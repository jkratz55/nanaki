package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	partitionPrefix = "metric_samples_"
	partitionDate   = "20060102"
	oneDay          = 24 * time.Hour
)

// MetricPartitions creates and drops the partitions of the table metric_samples. Each has
// the samples of one day in UTC. These statements accept no parameters, which is why they
// are not among the generated queries.
type MetricPartitions struct {
	pool *pgxpool.Pool
}

// NewMetricPartitions returns MetricPartitions that use the connections of store.
func NewMetricPartitions(store *Store) *MetricPartitions {
	return &MetricPartitions{pool: store.pool}
}

// Create creates the partitions for the days that contain the given times, as far as they
// do not exist, and returns the names of the new ones.
func (p *MetricPartitions) Create(ctx context.Context, times ...time.Time) (created []string, err error) {
	err = p.change(ctx, func(tx pgx.Tx, existing map[string]time.Time) error {
		for _, t := range times {
			day := t.UTC().Truncate(oneDay)
			name := partitionPrefix + day.Format(partitionDate)
			if _, exists := existing[name]; exists {
				continue
			}
			_, err := tx.Exec(ctx, fmt.Sprintf("CREATE TABLE %s PARTITION OF metric_samples FOR VALUES FROM ('%s') TO ('%s')",
				pgx.Identifier{name}.Sanitize(), day.Format(time.RFC3339), day.Add(oneDay).Format(time.RFC3339)))
			if err != nil {
				return fmt.Errorf("create partition %s: %w", name, err)
			}
			existing[name] = day
			created = append(created, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// DropBefore drops the partitions in which everything is older than limit, and returns
// their names.
func (p *MetricPartitions) DropBefore(ctx context.Context, limit time.Time) (dropped []string, err error) {
	err = p.change(ctx, func(tx pgx.Tx, existing map[string]time.Time) error {
		for name, day := range existing {
			if day.Add(oneDay).After(limit) {
				continue
			}
			if _, err := tx.Exec(ctx, "DROP TABLE "+pgx.Identifier{name}.Sanitize()); err != nil {
				return fmt.Errorf("drop partition %s: %w", name, err)
			}
			dropped = append(dropped, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return dropped, nil
}

// change calls run with the partitions that exist and the day that each is for. Only one
// change happens at a time.
func (p *MetricPartitions) change(ctx context.Context, run func(tx pgx.Tx, existing map[string]time.Time) error) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		// A change has to wait for whoever is using the table, and everyone who comes later
		// waits for the change. That must not take long. The next attempt may be luckier.
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '3s'"); err != nil {
			return err
		}
		// Reading and writing samples goes on under this lock.
		if _, err := tx.Exec(ctx, "LOCK TABLE metric_samples IN SHARE UPDATE EXCLUSIVE MODE"); err != nil {
			return fmt.Errorf("wait for another change of the partitions: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
			WHERE i.inhparent = 'metric_samples'::regclass`)
		if err != nil {
			return err
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		existing := map[string]time.Time{}
		for _, name := range names {
			// One that somebody else has made is none of our business.
			if day, err := time.Parse(partitionPrefix+partitionDate, name); err == nil {
				existing[name] = day
			}
		}
		return run(tx, existing)
	})
}
