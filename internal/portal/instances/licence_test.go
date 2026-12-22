package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

func TestLicence_Limits(t *testing.T) {
	counts := licence{"2.2.1": true, "2.3.0": false}
	for version, want := range map[string]bool{"2.2.1": true, "2.3.0": false, "1.27.0": false, "2.1.0": true, "2.10.0": true, "": false} {
		assert.Equal(t, want, counts.limits(version), version)
	}
}

func TestLicence_Added(t *testing.T) {
	small, large, free, redis := instancespectest.DragonflySpec(), instancespectest.DragonflySpec(), instancespectest.DragonflySpec(), instancespectest.RedisSpec()
	large.Replicas, free.Version = 3, "1.27.0"
	counts := licence{}
	assert.Equal(t, 8, counts.added(nil, &small))
	assert.Equal(t, 4, counts.added(&small, &large))
	assert.Zero(t, counts.added(&large, &small))
	assert.Equal(t, 8, counts.added(&free, &small), "an upgrade can bring an instance under the licence")
	assert.Zero(t, counts.added(nil, &redis))
}

func TestCheckLicence_CountsWhatIsNotManaged(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	for name, version := range map[string]string{"counted": "2.2.1", "free": "1.27.0", "gone": "2.2.1"} {
		status := "ready"
		if name == "gone" {
			status = "deleted"
		}
		dbtest.Execute(t, o.store, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, version, vcpus)
			VALUES (gen_random_uuid(), $1, 'dragonfly', $2, 'dragonfly', 'dragonfly', false, $3, $4, 10)`, o.ClusterID, name, status, version)
	}
	spec := instancespectest.DragonflySpec()
	check := func(limit int) string {
		refusal, err := checkLicence(t.Context(), o.store.Queries, config.DragonflyConfig{LicenseVCPULimit: limit}, nil, &spec)
		require.NoError(t, err)
		return refusal
	}
	assert.Empty(t, check(18))
	assert.Contains(t, check(17), "17 vCPUs in total. 10 are in use or requested, and this adds 8")
	assert.Empty(t, check(0))
}
