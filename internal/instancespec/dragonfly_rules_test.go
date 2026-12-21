package instancespec_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
)

func TestCheckDragonfly(t *testing.T) {
	withTiering := func(gb int) func(*instancespec.InstanceSpec) {
		return func(s *instancespec.InstanceSpec) {
			s.Dragonfly.Tiering = &instancespec.TieringOptions{StorageGb: gb, StorageClassName: "nvme"}
		}
	}
	tieringOn := func(s *instancespec.EnvironmentSettings) { s.Dragonfly.TieringEnabled = true }
	tests := []struct {
		name     string
		settings func(*instancespec.EnvironmentSettings)
		existing func(*instancespec.InstanceSpec) // nil when creating
		change   func(*instancespec.InstanceSpec)
		field    string
		code     instancespec.Code // "" when allowed
	}{
		{
			name:   "F2 no shards",
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Shards = 0 },
			field:  "dragonfly.shards", code: instancespec.CodeShardsOutOfRange,
		},
		{
			name:   "F2 more shards than the environment allows",
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Shards = 17 },
			field:  "dragonfly.shards", code: instancespec.CodeShardsOutOfRange,
		},
		{
			name:   "F3 below the environment's memory per shard",
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Shards = 16; s.MemoryMb = 7936 },
			field:  "memoryMb", code: instancespec.CodeMemoryTooSmallForShards,
		},
		{
			name:     "F3 Dragonfly's own floor applies even if the environment sets none",
			settings: func(s *instancespec.EnvironmentSettings) { s.Dragonfly.MinMemoryPerShardMb = 0 },
			change:   func(s *instancespec.InstanceSpec) { s.Dragonfly.Shards = 4; s.MemoryMb = 1024 },
			field:    "memoryMb", code: instancespec.CodeMemoryTooSmallForShards,
		},
		{
			name:     "F3 exactly Dragonfly's floor",
			settings: func(s *instancespec.EnvironmentSettings) { s.Dragonfly.MinMemoryPerShardMb = 0 },
			change:   func(s *instancespec.InstanceSpec) { s.Dragonfly.Shards = 4; s.MemoryMb = 1280 },
		},
		{
			name:     "a raised memory per shard does not affect existing instances",
			settings: func(s *instancespec.EnvironmentSettings) { s.Dragonfly.MinMemoryPerShardMb = 4096 },
			existing: func(*instancespec.InstanceSpec) {},
			change:   func(s *instancespec.InstanceSpec) { s.Replicas = 3 },
		},
		{
			name:   "F4 malformed schedule",
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot.Cron = "every day" },
			field:  "dragonfly.snapshot.cron", code: instancespec.CodeInvalidCron,
		},
		{
			name:   "F4 schedule with a library extension",
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot.Cron = "@daily" },
			field:  "dragonfly.snapshot.cron", code: instancespec.CodeInvalidCron,
		},
		{
			name:   "F4 schedule with a time zone",
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot.Cron = "TZ=UTC 0 * * * *" },
			field:  "dragonfly.snapshot.cron", code: instancespec.CodeInvalidCron,
		},
		{
			name:   "a snapshot volume without a schedule",
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot.Cron = "" },
		},
		{
			name:   "no snapshot volume",
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot = nil },
		},
		{
			name:   "F5 snapshot volume too small",
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot.StorageGb = 9 },
			field:  "dragonfly.snapshot.storageGb", code: instancespec.CodeSnapshotVolumeTooSmall,
		},
		{
			name:     "F5 memory outgrows the existing snapshot volume",
			existing: func(*instancespec.InstanceSpec) {},
			change:   func(s *instancespec.InstanceSpec) { s.MemoryMb = 16384 },
			field:    "dragonfly.snapshot.storageGb", code: instancespec.CodeSnapshotVolumeTooSmall,
		},
		{
			name: "F6 tiering switched off", change: withTiering(32),
			field: "dragonfly.tiering", code: instancespec.CodeTieringNotAvailable,
		},
		{name: "F6 tiering", settings: tieringOn, change: withTiering(32)},
		{
			name: "F6 tiering volume too small", settings: tieringOn, change: withTiering(0),
			field: "dragonfly.tiering.storageGb", code: instancespec.CodeTieringStorageRange,
		},
		{
			name: "F6 tiering volume too large", settings: tieringOn, change: withTiering(1025),
			field: "dragonfly.tiering.storageGb", code: instancespec.CodeTieringStorageRange,
		},
		{
			name: "F6 more shards than the existing tiering volume holds", settings: tieringOn, existing: withTiering(1),
			change: func(s *instancespec.InstanceSpec) { withTiering(1)(s); s.Dragonfly.Shards = 8 },
			field:  "dragonfly.shards", code: instancespec.CodeShardsOutOfRange,
		},
		{
			name: "switching tiering off does not affect existing instances", existing: withTiering(32), change: withTiering(32),
		},
		{
			name: "U4 the schedule may change", existing: func(*instancespec.InstanceSpec) {},
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot.Cron = "0 3 * * *" },
		},
		{
			name: "U4 snapshot volume resized", existing: func(*instancespec.InstanceSpec) {},
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot.StorageGb = 32 },
			field:  "dragonfly.snapshot", code: instancespec.CodeImmutableField,
		},
		{
			name: "U4 snapshot volume removed", existing: func(*instancespec.InstanceSpec) {},
			change: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot = nil },
			field:  "dragonfly.snapshot", code: instancespec.CodeImmutableField,
		},
		{
			name:     "U4 snapshot volume added",
			existing: func(s *instancespec.InstanceSpec) { s.Dragonfly.Snapshot = nil },
			change:   func(*instancespec.InstanceSpec) {},
			field:    "dragonfly.snapshot", code: instancespec.CodeImmutableField,
		},
		{
			name: "U5 tiering added", settings: tieringOn, existing: func(*instancespec.InstanceSpec) {}, change: withTiering(32),
			field: "dragonfly.tiering", code: instancespec.CodeImmutableField,
		},
		{
			name: "U5 tiering resized", settings: tieringOn, existing: withTiering(32), change: withTiering(64),
			field: "dragonfly.tiering", code: instancespec.CodeImmutableField,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			catalog, spec := instancespectest.NewCatalog(), instancespectest.DragonflySpec()
			if tt.settings != nil {
				catalog.ChangeSettings(tt.settings)
			}
			tt.change(&spec)
			var existing *instancespec.InstanceSpec
			if tt.existing != nil {
				existing = new(instancespectest.DragonflySpec())
				tt.existing(existing)
			}

			problems := instancespec.Validate(spec, existing, catalog, instancespec.ValidateOptions{})

			if tt.code == "" {
				assert.Empty(t, problems)
				return
			}
			require.Len(t, problems, 1, "%v", problems)
			assert.Equal(t, tt.field, problems[0].Field)
			assert.Equal(t, tt.code, problems[0].Code)
		})
	}
}
