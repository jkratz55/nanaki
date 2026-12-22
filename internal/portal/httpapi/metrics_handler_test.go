package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/metrics"
)

func TestMetricsHandler_GetInstanceMetrics(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	mine, theirs := "/instances/"+r.instance(t, "a").ID.String()+"/metrics", "/instances/"+r.instance(t, "b").ID.String()+"/metrics"
	r.execute(t, `CREATE TABLE now PARTITION OF metric_samples DEFAULT;
		INSERT INTO metric_samples (instance_id, at, reachable, keys)
		SELECT id, date_trunc('minute', now()) - interval '10 minutes', true, 7 FROM instances`)
	for query, want := range map[string]struct{ points, step int }{
		"": {120, 30}, "?range=1h": {120, 30}, "?range=6h": {180, 120}, "?range=24h": {288, 300}, "?range=7d": {336, 1800},
	} {
		var history apigen.InstanceMetrics
		require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, mine+query, nil, &history).status, query)
		assert.Equal(t, want.step, history.StepSeconds, query)
		require.Len(t, history.Timestamps, want.points, query)
		assert.Equal(t, history.From.Unix(), history.Timestamps[0], query)
		assert.Equal(t, time.Duration(want.points*want.step)*time.Second, history.To.Sub(history.From), query)
		assert.Len(t, history.Series.Keys, want.points, query)
		assert.Nil(t, history.Series.Keys[0], query)
	}
	r.refused(t, "ada@example.com", http.MethodGet, mine+"?range=1y", nil, http.StatusBadRequest)
	r.refused(t, "ada@example.com", http.MethodGet, theirs, nil, http.StatusNotFound)
	r.refused(t, administrator, http.MethodGet, "/instances/"+uuid.NewString()+"/metrics", nil, http.StatusNotFound)
}

func TestNewInstanceMetrics(t *testing.T) {
	from := time.Unix(600, 0).UTC()
	window := metrics.Window{From: from, To: from.Add(2 * time.Minute), Step: time.Minute}
	history := newInstanceMetrics(window, []metrics.Bucket{{}, {
		Reachable: new(1.0), UsedMemoryBytes: new(2.0), UsedMemoryBytesMax: new(3.0), MaxMemoryBytes: new(4.0), RSSBytes: new(5.0),
		ConnectedClients: new(6.0), ConnectedClientsMax: new(7.0), BlockedClients: new(8.0), OpsPerSec: new(9.0), HitRate: new(10.0),
		Keys: new(11.0), EvictedKeysPerSec: new(12.0), ExpiredKeysPerSec: new(13.0), NetInputBytesPerSec: new(14.0),
		NetOutputBytesPerSec: new(15.0), CPUCoresUsed: new(16.0), MaxReplicationLagBytes: new(17.0), MaxReplicationLagBytesMax: new(18.0),
		ConnectedReplicas: new(19.0), RejectedConnectionsPerSec: new(20.0), MemFragmentationRatio: new(21.0),
	}})
	values := func(value float64) apigen.MetricSeries { return apigen.MetricSeries{nil, &value} }
	want := apigen.InstanceMetrics{From: from, To: window.To, StepSeconds: 60, Timestamps: []int64{600, 660}}
	s := &want.Series
	s.Reachable, s.UsedMemoryBytes, s.UsedMemoryBytesMax, s.MaxMemoryBytes, s.RssBytes = values(1), values(2), values(3), values(4), values(5)
	s.ConnectedClients, s.ConnectedClientsMax, s.BlockedClients, s.OpsPerSec, s.HitRate = values(6), values(7), values(8), values(9), values(10)
	s.Keys, s.EvictedKeysPerSec, s.ExpiredKeysPerSec, s.NetInputBytesPerSec = values(11), values(12), values(13), values(14)
	s.NetOutputBytesPerSec, s.CPUCoresUsed, s.MaxReplicationLagBytes = values(15), values(16), values(17)
	s.MaxReplicationLagBytesMax, s.ConnectedReplicas, s.RejectedConnectionsPerSec, s.MemFragmentationRatio = values(18), values(19), values(20), values(21)
	assert.Equal(t, want, history)
}
