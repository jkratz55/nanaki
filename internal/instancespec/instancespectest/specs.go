package instancespectest

import "github.com/jkratz55/nanaki/internal/instancespec"

// RedisSpec returns a Redis instance that is valid in NewCatalog.
func RedisSpec() instancespec.InstanceSpec {
	return instancespec.InstanceSpec{
		SpecVersion: instancespec.CurrentSpecVersion,
		Engine:      instancespec.EngineRedis,
		Name:        "orders-cache",
		Environment: Environment,
		Team:        Team,
		CostCenter:  CostCenter,
		Version:     RedisVersion,
		MemoryMb:    4096,
		Replicas:    3,
		Config:      map[string]string{"maxmemory-policy": "allkeys-lru"},
		Redis:       &instancespec.RedisOptions{StorageGb: 8, StorageClassName: "managed-csi-premium"},
	}
}

// DragonflySpec returns a Dragonfly instance with a snapshot volume that is
// valid in NewCatalog.
func DragonflySpec() instancespec.InstanceSpec {
	return instancespec.InstanceSpec{
		SpecVersion: instancespec.CurrentSpecVersion,
		Engine:      instancespec.EngineDragonfly,
		Name:        "session-store",
		Environment: Environment,
		Team:        Team,
		CostCenter:  CostCenter,
		Version:     DragonflyVersion,
		MemoryMb:    8192,
		Replicas:    2,
		Config:      map[string]string{"cache_mode": "true"},
		Dragonfly: &instancespec.DragonflyOptions{
			Shards: 4,
			Snapshot: &instancespec.SnapshotOptions{
				Cron: "0 */6 * * *", StorageGb: 16, StorageClassName: "managed-csi-premium",
			},
		},
	}
}
