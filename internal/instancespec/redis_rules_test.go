package instancespec_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
)

func TestCheckRedis(t *testing.T) {
	tests := []struct {
		name     string
		updating bool
		settings func(*instancespec.EnvironmentSettings)
		change   func(*instancespec.InstanceSpec)
		field    string
		code     instancespec.Code // "" when allowed
	}{
		{
			name:     "R2 even replicas, even if the environment offers them",
			settings: func(s *instancespec.EnvironmentSettings) { s.Redis.AllowedReplicas = []int{3, 4} },
			change:   func(s *instancespec.InstanceSpec) { s.Replicas = 4 },
			field:    "replicas", code: instancespec.CodeReplicasNotAllowed,
		},
		{
			name:     "R2 a single replica",
			settings: func(s *instancespec.EnvironmentSettings) { s.Redis.AllowedReplicas = []int{1, 3} },
			change:   func(s *instancespec.InstanceSpec) { s.Replicas = 1 },
			field:    "replicas", code: instancespec.CodeReplicasNotAllowed,
		},
		{
			name:   "R2 five replicas",
			change: func(s *instancespec.InstanceSpec) { s.Replicas = 5 },
		},
		{
			name:   "R3 volume too small for the memory",
			change: func(s *instancespec.InstanceSpec) { s.Redis.StorageGb = 7 },
			field:  "redis.storageGb", code: instancespec.CodeStorageTooSmall,
		},
		{
			name: "R3 memory grows beyond the volume", updating: true,
			change: func(s *instancespec.InstanceSpec) { s.MemoryMb = 8192 },
			field:  "redis.storageGb", code: instancespec.CodeStorageTooSmall,
		},
		{
			name: "memory and volume grow together", updating: true,
			change: func(s *instancespec.InstanceSpec) { s.MemoryMb = 8192; s.Redis.StorageGb = 16 },
		},
		{
			name: "memory shrinks, volume stays", updating: true,
			change: func(s *instancespec.InstanceSpec) { s.MemoryMb = 1024 },
		},
		{
			name: "U3 volume shrinks", updating: true,
			change: func(s *instancespec.InstanceSpec) { s.MemoryMb = 1024; s.Redis.StorageGb = 2 },
			field:  "redis.storageGb", code: instancespec.CodeStorageCannotShrink,
		},
		{
			name: "U3 volume shrinks below what the memory needs", updating: true,
			change: func(s *instancespec.InstanceSpec) { s.Redis.StorageGb = 1 },
			field:  "redis.storageGb", code: instancespec.CodeStorageCannotShrink,
		},
		{
			name: "U3 storage class changes", updating: true,
			change: func(s *instancespec.InstanceSpec) { s.Redis.StorageClassName = "slow" },
			field:  "redis.storageClassName", code: instancespec.CodeImmutableField,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			catalog, spec := instancespectest.NewCatalog(), instancespectest.RedisSpec()
			if tt.settings != nil {
				catalog.ChangeSettings(tt.settings)
			}
			tt.change(&spec)
			var existing *instancespec.InstanceSpec
			if tt.updating {
				existing = new(instancespectest.RedisSpec())
			}

			problems := instancespec.Validate(spec, existing, catalog, instancespec.ValidateOptions{})

			if tt.code == "" {
				assert.Empty(t, problems)
				return
			}
			require.Len(t, problems, 1)
			assert.Equal(t, tt.field, problems[0].Field)
			assert.Equal(t, tt.code, problems[0].Code)
		})
	}
}
