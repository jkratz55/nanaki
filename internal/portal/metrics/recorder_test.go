package metrics

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

var testNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// query returns the first column of all rows.
func query[T any](t *testing.T, store *db.Store, sql string, arguments ...any) []T {
	t.Helper()
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	rows, err := connection.Query(t.Context(), sql, arguments...)
	require.NoError(t, err)
	values, err := pgx.CollectRows(rows, pgx.RowTo[T])
	require.NoError(t, err)
	return values
}

// addCluster creates a cluster with the instances, whose names are also their UIDs.
func addCluster(t *testing.T, store *db.Store, name string, instances ...string) (id string, instanceIDs map[string]string) {
	t.Helper()
	id, instanceIDs = naming.NewID(), map[string]string{}
	query[any](t, store, `INSERT INTO clusters (id, name, display_name) VALUES ($1, $2, $2)`, id, name)
	for _, instance := range instances {
		instanceIDs[instance] = naming.NewID()
		query[any](t, store, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, observed_uid)
			VALUES ($1, $2, 'x', $3, 'redis', 'redis_instance', false, 'ready', $3)`, instanceIDs[instance], id, instance)
	}
	return id, instanceIDs
}

func newSample(instance string, at time.Time) *agentpb.MetricSample {
	return &agentpb.MetricSample{
		Instance: &agentpb.InstanceRef{Namespace: "x", Name: instance, Uid: instance}, At: timestamppb.New(at), Reachable: true,
	}
}

func newTestRecorder(t *testing.T, store *db.Store) *Recorder {
	t.Helper()
	return NewRecorder(store, 7*oneDay, clock.NewFake(testNow), prometheus.NewRegistry(), zaptest.NewLogger(t))
}

func TestRecorder_Record(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster, instances := addCluster(t, store, "east", "a", "gone")
	other, _ := addCluster(t, store, "west", "a")
	query[any](t, store, `UPDATE instances SET status = 'deleted' WHERE name = 'gone'`)
	r := newTestRecorder(t, store)
	successor := newSample("a", testNow.Add(time.Second))
	successor.Instance.Uid = "another"
	oldest, latest := testNow.Add(-7*oneDay), testNow.Add(maxAhead)
	samples := []*agentpb.MetricSample{
		newSample("a", testNow), newSample("a", oldest), newSample("a", latest), // There are no partitions yet.
		newSample("a", testNow),                                        // twice
		newSample("b", testNow), newSample("gone", testNow), successor, // no such instance
		newSample("a", oldest.Add(-time.Second)), newSample("a", latest.Add(time.Second)), newSample("a", testNow.AddDate(1, 0, 0)),
		{Instance: &agentpb.InstanceRef{Namespace: "x", Name: "a", Uid: "a"}}, // no time
	}
	require.NoError(t, r.Record(t.Context(), cluster, samples))
	assert.Equal(t, []time.Time{oldest, testNow, latest},
		query[time.Time](t, store, `SELECT at AT TIME ZONE 'UTC' FROM metric_samples WHERE instance_id = $1 ORDER BY at`, instances["a"]))
	assert.Equal(t, 3.0, testutil.ToFloat64(r.ingested))
	assert.Equal(t, 4.0, testutil.ToFloat64(r.rejected.WithLabelValues("timestamp")))
	assert.Equal(t, 4.0, testutil.ToFloat64(r.rejected.WithLabelValues("unknown")))

	require.NoError(t, r.Record(t.Context(), other, samples[:1]))
	assert.Equal(t, []int64{4}, query[int64](t, store, `SELECT count(*) FROM metric_samples`))
	require.NoError(t, r.Record(t.Context(), cluster, nil))

	query[any](t, store, `ALTER TABLE metric_samples RENAME TO away`)
	assert.ErrorContains(t, r.Record(t.Context(), cluster, samples), "store the samples")
}

func TestRecorder_Record_KeepsEveryValue(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster, _ := addCluster(t, store, "east", "a")
	sample := newSample("a", testNow)
	sample.UsedMemoryBytes, sample.MaxMemoryBytes, sample.RssBytes = 1, math.MaxInt64, 3
	sample.ConnectedClients, sample.BlockedClients, sample.OpsPerSec, sample.HitRate, sample.Keys = 4, 5, 6, 0.7, 8
	sample.EvictedKeysPerSec, sample.ExpiredKeysPerSec, sample.NetInputBytesPerSec, sample.NetOutputBytesPerSec = 9, 10, 11, 12
	sample.CpuCoresUsed, sample.MaxReplicationLagBytes, sample.ConnectedReplicas = 13.5, 14, 15
	sample.RejectedConnectionsPerSec, sample.MemFragmentationRatio = 16, 17
	require.NoError(t, newTestRecorder(t, store).Record(t.Context(), cluster, []*agentpb.MetricSample{sample}))
	assert.JSONEq(t, `{"reachable": true, "used_memory_bytes": 1, "max_memory_bytes": 9223372036854775807, "rss_bytes": 3,
		"connected_clients": 4, "blocked_clients": 5, "ops_per_sec": 6, "hit_rate": 0.7, "keys": 8, "evicted_keys_per_sec": 9,
		"expired_keys_per_sec": 10, "net_input_bytes_per_sec": 11, "net_output_bytes_per_sec": 12, "cpu_cores_used": 13.5,
		"max_replication_lag_bytes": 14, "connected_replicas": 15, "rejected_connections_per_sec": 16, "mem_fragmentation_ratio": 17}`,
		query[string](t, store, `SELECT (to_jsonb(m) - 'instance_id' - 'at')::text FROM metric_samples m`)[0])
}

func TestNewRow_LeavesOutWhatIsNotKnown(t *testing.T) {
	silent := newSample("a", testNow)
	silent.Reachable, silent.ConnectedClients, silent.HitRate = false, 3, 0.5
	want := row{Namespace: "x", Name: "a", UID: "a", At: testNow}
	assert.Equal(t, want, newRow(silent), "the replicas alone do not make the numbers right")

	strange := newSample("a", testNow)
	strange.UsedMemoryBytes, strange.MaxMemoryBytes, strange.RssBytes, strange.Keys = 1<<63, 1<<63, 1<<63, 1<<63
	strange.ConnectedClients, strange.BlockedClients, strange.ConnectedReplicas = 1<<31, 1<<31, 1<<31
	strange.OpsPerSec, strange.HitRate, strange.EvictedKeysPerSec, strange.ExpiredKeysPerSec = math.NaN(), -1, math.Inf(1), math.Inf(-1)
	strange.NetInputBytesPerSec, strange.NetOutputBytesPerSec, strange.CpuCoresUsed, strange.RejectedConnectionsPerSec = -1, -1, -1, -1
	strange.MaxReplicationLagBytes = -1
	want.Reachable = true
	assert.Equal(t, want, newRow(strange))
}

func TestIsPartitionMissing(t *testing.T) {
	assert.True(t, isPartitionMissing(&pgconn.PgError{Code: "23514"}))
	assert.False(t, isPartitionMissing(&pgconn.PgError{Code: "23505"}))
	assert.False(t, isPartitionMissing(errors.New("23514")))
	assert.False(t, isPartitionMissing(nil))
}
