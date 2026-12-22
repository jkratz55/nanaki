package metrics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

func TestNewPartitionJob(t *testing.T) {
	store := dbtest.NewStore(t)
	now := clock.NewFake(time.Date(2026, 12, 22, 23, 59, 0, 0, time.UTC))
	old := now.Now().Add(-7 * oneDay)
	_, err := db.NewMetricPartitions(store).Create(t.Context(), old.Add(-2*oneDay), old.Add(-oneDay), old)
	require.NoError(t, err)

	job := NewPartitionJob(store, 7*oneDay, now, zaptest.NewLogger(t))
	assert.True(t, job.Singleton)
	unlock, locked, err := db.NewLocker(store).TryLock(t.Context(), job.Name) // As the runner does it.
	require.NoError(t, err)
	require.True(t, locked)
	require.NoError(t, job.Run(t.Context()))
	require.NoError(t, unlock())
	want := []string{"metric_samples_20261215", "metric_samples_20261222", "metric_samples_20261223", "metric_samples_20261224"}
	assert.Equal(t, want, query[string](t, store, `SELECT inhrelid::regclass::text FROM pg_inherits
		WHERE inhparent = 'metric_samples'::regclass ORDER BY 1`))
	require.NoError(t, job.Run(t.Context()))
}
