package db

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// partitions returns the partitions of metric_samples.
func partitions(t *testing.T, store *Store) []string {
	t.Helper()
	return read[[]string](t, store, `SELECT coalesce(array_agg(inhrelid::regclass::text ORDER BY inhrelid::regclass::text), '{}')
		FROM pg_inherits WHERE inhparent = 'metric_samples'::regclass`)
}

func TestMetricPartitions_Create(t *testing.T) {
	store := newMigratedStore(t)
	p := NewMetricPartitions(store)
	evening := time.Date(2026, 12, 31, 20, 0, 0, 0, time.FixedZone("EST", -5*3600)) // It is January in UTC.
	created, err := p.Create(t.Context(), evening, evening.Add(-oneDay), evening)
	require.NoError(t, err)
	assert.Equal(t, []string{"metric_samples_20270101", "metric_samples_20261231"}, created)
	created, err = p.Create(t.Context(), evening, evening.Add(oneDay))
	require.NoError(t, err)
	assert.Equal(t, []string{"metric_samples_20270102"}, created)
	assert.Equal(t, []string{"metric_samples_20261231", "metric_samples_20270101", "metric_samples_20270102"}, partitions(t, store))

	insert := `INSERT INTO metric_samples (instance_id, at, reachable) VALUES (gen_random_uuid(), $1, true)`
	for at, want := range map[string]string{
		"2026-12-31T00:00:00Z": "metric_samples_20261231", "2026-12-31T23:59:59.999999Z": "metric_samples_20261231",
		"2027-01-01T00:00:00Z": "metric_samples_20270101", "2027-01-02T23:59:59.999999Z": "metric_samples_20270102",
	} {
		require.NoError(t, execute(t, store, insert, at))
		assert.Equal(t, want, read[string](t, store, `SELECT tableoid::regclass::text FROM metric_samples WHERE at = $1::timestamptz`, at))
	}
	assert.ErrorContains(t, execute(t, store, insert, "2027-01-03T00:00:00Z"), "no partition")
}

func TestMetricPartitions_Create_ByManyAtOnce(t *testing.T) {
	store := newMigratedStore(t)
	now := time.Now()
	var running sync.WaitGroup
	for range 4 {
		running.Go(func() {
			_, err := NewMetricPartitions(store).Create(t.Context(), now, now.Add(oneDay))
			assert.NoError(t, err)
		})
	}
	running.Wait()
	assert.Len(t, partitions(t, store), 2)
}

func TestMetricPartitions_DropBefore(t *testing.T) {
	store := newMigratedStore(t)
	p := NewMetricPartitions(store)
	first := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	_, err := p.Create(t.Context(), first, first.Add(oneDay), first.Add(2*oneDay))
	require.NoError(t, err)
	require.NoError(t, execute(t, store, `CREATE TABLE elsewhere PARTITION OF metric_samples FOR VALUES FROM ('2020-01-01') TO ('2020-01-02')`))

	dropped, err := p.DropBefore(t.Context(), first.Add(oneDay-time.Second))
	require.NoError(t, err)
	assert.Empty(t, dropped, "its last second is not old enough")
	dropped, err = p.DropBefore(t.Context(), first.Add(oneDay))
	require.NoError(t, err)
	assert.Equal(t, []string{"metric_samples_20261220"}, dropped)
	assert.Equal(t, []string{"elsewhere", "metric_samples_20261221", "metric_samples_20261222"}, partitions(t, store))
}

// Whoever waits for a lock on a table makes everybody else wait too.
func TestMetricPartitions_Create_DoesNotWaitLong(t *testing.T) {
	store := newMigratedStore(t)
	require.NoError(t, pgx.BeginFunc(t.Context(), store.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "LOCK TABLE metric_samples IN ACCESS SHARE MODE"); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		_, err := NewMetricPartitions(store).Create(ctx, time.Now())
		assert.ErrorContains(t, err, "lock timeout")
		return nil
	}))
}
