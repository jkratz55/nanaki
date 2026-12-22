package metrics

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// Bucket is what the samples of one step of a Window say. A value is the average, or the
// maximum if its name says so, and nil if no sample has it.
type Bucket struct {
	// Reachable is the share of samples for which the master answered.
	Reachable                 *float64 `json:"reachable"`
	UsedMemoryBytes           *float64 `json:"used_memory_bytes"`
	UsedMemoryBytesMax        *float64 `json:"used_memory_bytes_max"`
	MaxMemoryBytes            *float64 `json:"max_memory_bytes"`
	RSSBytes                  *float64 `json:"rss_bytes"`
	ConnectedClients          *float64 `json:"connected_clients"`
	ConnectedClientsMax       *float64 `json:"connected_clients_max"`
	BlockedClients            *float64 `json:"blocked_clients"`
	OpsPerSec                 *float64 `json:"ops_per_sec"`
	HitRate                   *float64 `json:"hit_rate"`
	Keys                      *float64 `json:"keys"`
	EvictedKeysPerSec         *float64 `json:"evicted_keys_per_sec"`
	ExpiredKeysPerSec         *float64 `json:"expired_keys_per_sec"`
	NetInputBytesPerSec       *float64 `json:"net_input_bytes_per_sec"`
	NetOutputBytesPerSec      *float64 `json:"net_output_bytes_per_sec"`
	CPUCoresUsed              *float64 `json:"cpu_cores_used"`
	MaxReplicationLagBytes    *float64 `json:"max_replication_lag_bytes"`
	MaxReplicationLagBytesMax *float64 `json:"max_replication_lag_bytes_max"`
	ConnectedReplicas         *float64 `json:"connected_replicas"`
	RejectedConnectionsPerSec *float64 `json:"rejected_connections_per_sec"`
	MemFragmentationRatio     *float64 `json:"mem_fragmentation_ratio"`
}

// Read returns one Bucket for every step of the window, also if there are no samples.
func Read(ctx context.Context, queries *dbgen.Queries, instanceID string, window Window) ([]Bucket, error) {
	documents, err := queries.ReadMetricBuckets(ctx, dbgen.ReadMetricBucketsParams{
		InstanceID: instanceID, StartsAt: window.From, EndsAt: window.To, StepSeconds: window.Step.Seconds(),
	})
	if err != nil {
		return nil, err
	}
	buckets := make([]Bucket, len(documents))
	for i, document := range documents {
		if document == nil {
			continue
		}
		if err := json.Unmarshal(document, &buckets[i]); err != nil {
			return nil, fmt.Errorf("decode a bucket of samples: %w", err)
		}
	}
	return buckets, nil
}
