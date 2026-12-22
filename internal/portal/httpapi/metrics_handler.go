package httpapi

import (
	"context"
	"time"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/metrics"
)

// metricsHandler shows how instances have been doing (SPEC §14.5).
type metricsHandler struct {
	store    *db.Store
	access   *access
	interval time.Duration // between two samples
	clock    clock.Clock
}

// metricRanges are the values of the parameter range.
var metricRanges = map[apigen.GetInstanceMetricsParamsRange]metrics.Range{
	apigen.GetInstanceMetricsParamsRangeN1H:  metrics.LastHour,
	apigen.GetInstanceMetricsParamsRangeN6H:  metrics.LastSixHours,
	apigen.GetInstanceMetricsParamsRangeN24H: metrics.LastDay,
	apigen.GetInstanceMetricsParamsRangeN7D:  metrics.LastWeek,
}

// GetInstanceMetrics returns the history of an instance.
func (h *metricsHandler) GetInstanceMetrics(
	ctx context.Context, request apigen.GetInstanceMetricsRequestObject,
) (apigen.GetInstanceMetricsResponseObject, error) {
	length := metrics.LastHour
	if request.Params.Range != nil {
		length = metricRanges[*request.Params.Range] // The contract allows no others.
	}
	window := length.Window(h.clock.Now(), h.interval)
	var buckets []metrics.Bucket
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) error {
		_, _, err := h.access.findInstance(ctx, queries, request.ID.String())
		if err != nil {
			return err
		}
		buckets, err = metrics.Read(ctx, queries, request.ID.String(), window)
		return err
	})
	if err != nil {
		return nil, err
	}
	return apigen.GetInstanceMetrics200JSONResponse(newInstanceMetrics(window, buckets)), nil
}

func newInstanceMetrics(window metrics.Window, buckets []metrics.Bucket) apigen.InstanceMetrics {
	type bucket = metrics.Bucket
	series := func(value func(bucket) *float64) apigen.MetricSeries { return convert(buckets, value) }
	answer := apigen.InstanceMetrics{
		From: window.From, To: window.To, StepSeconds: int(window.Step.Seconds()),
		Timestamps: convert(window.Starts(), time.Time.Unix),
	}
	s := &answer.Series
	s.Reachable = series(func(b bucket) *float64 { return b.Reachable })
	s.UsedMemoryBytes = series(func(b bucket) *float64 { return b.UsedMemoryBytes })
	s.UsedMemoryBytesMax = series(func(b bucket) *float64 { return b.UsedMemoryBytesMax })
	s.MaxMemoryBytes = series(func(b bucket) *float64 { return b.MaxMemoryBytes })
	s.RssBytes = series(func(b bucket) *float64 { return b.RSSBytes })
	s.ConnectedClients = series(func(b bucket) *float64 { return b.ConnectedClients })
	s.ConnectedClientsMax = series(func(b bucket) *float64 { return b.ConnectedClientsMax })
	s.BlockedClients = series(func(b bucket) *float64 { return b.BlockedClients })
	s.OpsPerSec = series(func(b bucket) *float64 { return b.OpsPerSec })
	s.HitRate = series(func(b bucket) *float64 { return b.HitRate })
	s.Keys = series(func(b bucket) *float64 { return b.Keys })
	s.EvictedKeysPerSec = series(func(b bucket) *float64 { return b.EvictedKeysPerSec })
	s.ExpiredKeysPerSec = series(func(b bucket) *float64 { return b.ExpiredKeysPerSec })
	s.NetInputBytesPerSec = series(func(b bucket) *float64 { return b.NetInputBytesPerSec })
	s.NetOutputBytesPerSec = series(func(b bucket) *float64 { return b.NetOutputBytesPerSec })
	s.CPUCoresUsed = series(func(b bucket) *float64 { return b.CPUCoresUsed })
	s.MaxReplicationLagBytes = series(func(b bucket) *float64 { return b.MaxReplicationLagBytes })
	s.MaxReplicationLagBytesMax = series(func(b bucket) *float64 { return b.MaxReplicationLagBytesMax })
	s.ConnectedReplicas = series(func(b bucket) *float64 { return b.ConnectedReplicas })
	s.RejectedConnectionsPerSec = series(func(b bucket) *float64 { return b.RejectedConnectionsPerSec })
	s.MemFragmentationRatio = series(func(b bucket) *float64 { return b.MemFragmentationRatio })
	return answer
}
