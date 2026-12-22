package metrics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

func TestRead(t *testing.T) {
	store := dbtest.NewStore(t)
	cluster, instances := addCluster(t, store, "east", "a", "b")
	window := Window{From: testNow.Add(-6 * time.Minute), To: testNow, Step: 2 * time.Minute}
	sample := func(instance string, at time.Time, value uint32) *agentpb.MetricSample {
		s, f := newSample(instance, at), float64(value)
		s.UsedMemoryBytes, s.MaxMemoryBytes, s.RssBytes = uint64(value), uint64(value+1), uint64(value+2)
		s.ConnectedClients, s.BlockedClients, s.OpsPerSec, s.HitRate, s.Keys = value+3, value+4, f+5, f/100, uint64(value+6)
		s.EvictedKeysPerSec, s.ExpiredKeysPerSec, s.NetInputBytesPerSec, s.NetOutputBytesPerSec = f+7, f+8, f+9, f+10
		s.CpuCoresUsed, s.MaxReplicationLagBytes, s.ConnectedReplicas = f+11, int64(value)+12, value+13
		s.RejectedConnectionsPerSec, s.MemFragmentationRatio = f+14, f+15
		return s
	}
	silent := newSample("a", window.From.Add(5*time.Minute))
	silent.Reachable = false
	idle := sample("a", window.From.Add(5*time.Minute+time.Second), 40)
	idle.HitRate, idle.MaxReplicationLagBytes = -1, -1
	require.NoError(t, newTestRecorder(t, store).Record(t.Context(), cluster, []*agentpb.MetricSample{
		sample("a", window.From.Add(-time.Microsecond), 1000),
		sample("a", window.From, 10), sample("a", window.From.Add(2*time.Minute-time.Microsecond), 30),
		silent, idle,
		sample("a", window.To, 1000), sample("b", window.From, 1000),
	}))

	buckets, err := Read(t.Context(), store.Queries, instances["a"], window)
	require.NoError(t, err)
	assert.Equal(t, []Bucket{
		{
			Reachable: new(1.0), UsedMemoryBytes: new(20.0), UsedMemoryBytesMax: new(30.0), MaxMemoryBytes: new(21.0), RSSBytes: new(22.0),
			ConnectedClients: new(23.0), ConnectedClientsMax: new(33.0), BlockedClients: new(24.0), OpsPerSec: new(25.0), HitRate: new(0.2),
			Keys: new(26.0), EvictedKeysPerSec: new(27.0), ExpiredKeysPerSec: new(28.0), NetInputBytesPerSec: new(29.0),
			NetOutputBytesPerSec: new(30.0), CPUCoresUsed: new(31.0), MaxReplicationLagBytes: new(32.0), MaxReplicationLagBytesMax: new(42.0),
			ConnectedReplicas: new(33.0), RejectedConnectionsPerSec: new(34.0), MemFragmentationRatio: new(35.0),
		},
		{},
		{
			Reachable: new(0.5), UsedMemoryBytes: new(40.0), UsedMemoryBytesMax: new(40.0), MaxMemoryBytes: new(41.0), RSSBytes: new(42.0),
			ConnectedClients: new(43.0), ConnectedClientsMax: new(43.0), BlockedClients: new(44.0), OpsPerSec: new(45.0),
			Keys: new(46.0), EvictedKeysPerSec: new(47.0), ExpiredKeysPerSec: new(48.0), NetInputBytesPerSec: new(49.0),
			NetOutputBytesPerSec: new(50.0), CPUCoresUsed: new(51.0),
			ConnectedReplicas: new(53.0), RejectedConnectionsPerSec: new(54.0), MemFragmentationRatio: new(55.0),
		},
	}, buckets)

	for _, length := range []Range{LastHour, LastSixHours, LastDay, LastWeek} {
		window := length.Window(testNow, 0)
		buckets, err := Read(t.Context(), store.Queries, instances["a"], window)
		require.NoError(t, err)
		assert.Len(t, buckets, len(window.Starts()))
	}
}
