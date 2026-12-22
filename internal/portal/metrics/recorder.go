package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// maxAhead is how far the clock of an Agent may be ahead.
const maxAhead = 5 * time.Minute

// Why a sample is not stored, as the metrics call it.
const (
	reasonTimestamp = "timestamp" // too old, or in the future
	reasonUnknown   = "unknown"   // no such instance, or stored before
)

// Recorder stores the samples that Agents take (SPEC §13.7.5).
type Recorder struct {
	store      *db.Store
	partitions *db.MetricPartitions
	retention  time.Duration
	clock      clock.Clock
	ingested   prometheus.Counter
	rejected   *prometheus.CounterVec
	logger     *zap.Logger
}

// NewRecorder returns a Recorder. Samples older than retention are not worth storing.
func NewRecorder(
	store *db.Store, retention time.Duration, now clock.Clock, registerer prometheus.Registerer, logger *zap.Logger,
) *Recorder {
	factory := promauto.With(registerer)
	return &Recorder{
		store: store, partitions: db.NewMetricPartitions(store), retention: retention, clock: now, logger: logger.Named("metrics"),
		ingested: factory.NewCounter(prometheus.CounterOpts{
			Name: "nanaki_portal_metric_samples_ingested_total", Help: "Samples of instances that were stored.",
		}),
		rejected: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_portal_metric_samples_rejected_total",
			Help: "Samples of instances that were not stored, by reason (timestamp, unknown).",
		}, []string{"reason"}),
	}
}

// Record stores samples from the Agent of a cluster. It leaves out those that cannot be
// stored, so that they do not cost the others.
func (r *Recorder) Record(ctx context.Context, clusterID string, samples []*agentpb.MetricSample) error {
	now := r.clock.Now()
	var rows []row
	var times []time.Time
	for _, sample := range samples {
		at := sample.GetAt().AsTime()
		// There may be no partition for it, which would make the database refuse all.
		if at.Before(now.Add(-r.retention)) || at.After(now.Add(maxAhead)) {
			r.rejected.WithLabelValues(reasonTimestamp).Inc()
			continue
		}
		rows, times = append(rows, newRow(sample)), append(times, at)
	}
	if len(rows) == 0 {
		return nil
	}
	document, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("encode the samples: %w", err)
	}
	insert := dbgen.InsertMetricSamplesParams{ClusterID: clusterID, Samples: document}
	stored, err := r.store.InsertMetricSamples(ctx, insert)
	if isPartitionMissing(err) {
		created, createErr := r.partitions.Create(ctx, times...)
		if createErr != nil {
			return createErr
		}
		r.logger.Info("metric partitions created for samples that need them", zap.Strings("created", created))
		stored, err = r.store.InsertMetricSamples(ctx, insert)
	}
	if err != nil {
		return fmt.Errorf("store the samples: %w", err)
	}
	r.ingested.Add(float64(stored))
	r.rejected.WithLabelValues(reasonUnknown).Add(float64(int64(len(rows)) - stored))
	return nil
}

// isPartitionMissing recognizes "no partition of relation found for row". That is a
// violated check constraint for PostgreSQL, and the table has no others.
func isPartitionMissing(err error) bool {
	refusal, ok := errors.AsType[*pgconn.PgError](err)
	return ok && refusal.Code == "23514"
}

// row is a sample as the query InsertMetricSamples expects it. What is nil is not known.
type row struct {
	Namespace                 string    `json:"namespace"`
	Name                      string    `json:"name"`
	UID                       string    `json:"uid"`
	At                        time.Time `json:"at"`
	Reachable                 bool      `json:"reachable"`
	UsedMemoryBytes           *int64    `json:"used_memory_bytes"`
	MaxMemoryBytes            *int64    `json:"max_memory_bytes"`
	RSSBytes                  *int64    `json:"rss_bytes"`
	ConnectedClients          *int64    `json:"connected_clients"`
	BlockedClients            *int64    `json:"blocked_clients"`
	OpsPerSec                 *float64  `json:"ops_per_sec"`
	HitRate                   *float64  `json:"hit_rate"`
	Keys                      *int64    `json:"keys"`
	EvictedKeysPerSec         *float64  `json:"evicted_keys_per_sec"`
	ExpiredKeysPerSec         *float64  `json:"expired_keys_per_sec"`
	NetInputBytesPerSec       *float64  `json:"net_input_bytes_per_sec"`
	NetOutputBytesPerSec      *float64  `json:"net_output_bytes_per_sec"`
	CPUCoresUsed              *float64  `json:"cpu_cores_used"`
	MaxReplicationLagBytes    *int64    `json:"max_replication_lag_bytes"`
	ConnectedReplicas         *int64    `json:"connected_replicas"`
	RejectedConnectionsPerSec *float64  `json:"rejected_connections_per_sec"`
	MemFragmentationRatio     *float64  `json:"mem_fragmentation_ratio"`
}

// newRow leaves out what the sample does not really say. If the master did not answer, all
// numbers are missing or too low, and would pull down every average.
func newRow(sample *agentpb.MetricSample) row {
	ref := sample.GetInstance()
	r := row{Namespace: ref.GetNamespace(), Name: ref.GetName(), UID: ref.GetUid(), At: sample.GetAt().AsTime(), Reachable: sample.GetReachable()}
	if !r.Reachable {
		return r
	}
	r.UsedMemoryBytes = whole(sample.GetUsedMemoryBytes(), math.MaxInt64)
	r.MaxMemoryBytes = whole(sample.GetMaxMemoryBytes(), math.MaxInt64)
	r.RSSBytes = whole(sample.GetRssBytes(), math.MaxInt64)
	r.ConnectedClients = whole(uint64(sample.GetConnectedClients()), math.MaxInt32)
	r.BlockedClients = whole(uint64(sample.GetBlockedClients()), math.MaxInt32)
	r.OpsPerSec = number(sample.GetOpsPerSec())
	r.HitRate = number(sample.GetHitRate())
	r.Keys = whole(sample.GetKeys(), math.MaxInt64)
	r.EvictedKeysPerSec = number(sample.GetEvictedKeysPerSec())
	r.ExpiredKeysPerSec = number(sample.GetExpiredKeysPerSec())
	r.NetInputBytesPerSec = number(sample.GetNetInputBytesPerSec())
	r.NetOutputBytesPerSec = number(sample.GetNetOutputBytesPerSec())
	r.CPUCoresUsed = number(sample.GetCpuCoresUsed())
	if lag := sample.GetMaxReplicationLagBytes(); lag >= 0 {
		r.MaxReplicationLagBytes = &lag
	}
	r.ConnectedReplicas = whole(uint64(sample.GetConnectedReplicas()), math.MaxInt32)
	r.RejectedConnectionsPerSec = number(sample.GetRejectedConnectionsPerSec())
	if ratio := sample.GetMemFragmentationRatio(); ratio != 0 {
		r.MemFragmentationRatio = number(ratio)
	}
	return r
}

// whole returns nil for what the column cannot hold.
func whole(value, limit uint64) *int64 {
	if value > limit {
		return nil
	}
	return new(int64(value)) //nolint:gosec // The limit is at most the largest int64.
}

// number returns nil for negative numbers, which stand for "unknown", and for those that
// JSON does not have.
func number(value float64) *float64 {
	if value >= 0 && !math.IsInf(value, 0) {
		return &value
	}
	return nil
}
