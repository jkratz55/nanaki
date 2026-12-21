package instancespec

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The exact bytes are a file format: they are stored in every manifest in Git.
// If this test fails, existing manifests will all look edited by hand.
func TestCanonicalJSON_IsStable(t *testing.T) {
	tests := []struct {
		name string
		spec InstanceSpec
		want string
	}{
		{
			name: "redis",
			spec: InstanceSpec{
				SpecVersion: 1, Engine: EngineRedis, Name: "orders-cache", Environment: "prod-eastus2",
				Team: "payments", CostCenter: "CC-4411", Version: "8.12.2", MemoryMb: 4096, Replicas: 3, TLS: true,
				Config: map[string]string{"timeout": "300", "maxmemory-policy": "allkeys-lru"},
				Redis:  &RedisOptions{StorageGb: 8, StorageClassName: "managed-csi-premium"},
			},
			want: `{"specVersion":1,"engine":"redis","name":"orders-cache","environment":"prod-eastus2",` +
				`"team":"payments","costCenter":"CC-4411","version":"8.12.2","memoryMb":4096,"replicas":3,"tls":true,` +
				`"config":{"maxmemory-policy":"allkeys-lru","timeout":"300"},` +
				`"redis":{"storageGb":8,"storageClassName":"managed-csi-premium"}}`,
		},
		{
			name: "dragonfly",
			spec: InstanceSpec{
				SpecVersion: 1, Engine: EngineDragonfly, Name: "session-store", Environment: "dev",
				Team: "identity", CostCenter: "CC-2207", Version: "2.2.1", MemoryMb: 8192, Replicas: 2,
				Dragonfly: &DragonflyOptions{
					Shards:   4,
					Snapshot: &SnapshotOptions{Cron: "", StorageGb: 16, StorageClassName: "fast"},
				},
			},
			want: `{"specVersion":1,"engine":"dragonfly","name":"session-store","environment":"dev",` +
				`"team":"identity","costCenter":"CC-2207","version":"2.2.1","memoryMb":8192,"replicas":2,"tls":false,` +
				`"dragonfly":{"shards":4,"snapshot":{"cron":"","storageGb":16,"storageClassName":"fast"}}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CanonicalJSON(tt.spec)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))

			var decoded InstanceSpec
			require.NoError(t, json.Unmarshal(got, &decoded))
			again, err := CanonicalJSON(decoded)
			require.NoError(t, err)
			assert.Equal(t, string(got), string(again), "a round trip must not change a byte")
		})
	}
}

func TestCanonicalJSON_DoesNotEscapeHTML(t *testing.T) {
	got, err := CanonicalJSON(InstanceSpec{Config: map[string]string{"key": "a<b>&c"}})

	require.NoError(t, err)
	assert.Contains(t, string(got), `"a<b>&c"`)
}

func TestCanonicalJSON_TreatsEmptyAndMissingConfigAlike(t *testing.T) {
	missing, err := CanonicalJSON(InstanceSpec{})
	require.NoError(t, err)
	empty, err := CanonicalJSON(InstanceSpec{Config: map[string]string{}})
	require.NoError(t, err)

	assert.Equal(t, string(missing), string(empty))
}
