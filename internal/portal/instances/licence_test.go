package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/naming"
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

func TestReadLicenceUsage(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	usage, err := ReadLicenceUsage(t.Context(), o.store.Queries)
	require.NoError(t, err)
	assert.Equal(t, LicenceUsage{}, usage)

	insert := func(name, engine, status, version string, managed bool, vcpus any) (id string) {
		id = naming.NewID()
		dbtest.Execute(t, o.store, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, version, vcpus)
			VALUES ($1, $2, $4::text, $3, $4::text, $4::text, $5, $6, $7, $8)`, id, o.ClusterID, name, engine, managed, status, version, vcpus)
		return id
	}
	request := func(instance, kind, status string, before, after *instancespec.InstanceSpec) {
		dbtest.Execute(t, o.store, `INSERT INTO change_requests (id, instance_id, type, status, merge_policy, spec_before, spec_after)
			VALUES (gen_random_uuid(), $1, $2, $3, 'approval', $4, $5)`, instance, kind, status, before, after)
	}
	small, large := instancespectest.DragonflySpec(), instancespectest.DragonflySpec() // 8 and 12 vCPUs
	large.Replicas = 3
	grown := insert("grown", "dragonfly", "ready", "2.2.1", true, 8)
	request(grown, "update", "awaiting_approval", &small, &large) // 4 more
	request(grown, "update", "applied", &large, &small)
	shrunk := insert("shrunk", "dragonfly", "ready", "2.2.1", true, 12)
	request(shrunk, "update", "pr_open", &large, &small) // Takes 12 until that is merged.
	declined := insert("declined", "dragonfly", "ready", "2.2.1", true, 8)
	request(declined, "update", "declined", &small, &large)
	request(insert("new", "dragonfly", "requested", "2.2.1", true, 8), "create", "pending", nil, &small) // 8 more
	arriving := insert("arriving", "dragonfly", "provisioning", "2.2.1", true, 8)
	request(arriving, "create", "merged", nil, &small)
	leaving := insert("leaving", "dragonfly", "ready", "2.2.1", true, 8)
	request(leaving, "delete", "pr_open", &small, nil)
	found := insert("found", "dragonfly", "ready", "2.10.0", false, 6) // Not in the catalog.
	insert("free", "dragonfly", "ready", "1.27.0", false, 50)
	insert("gone", "dragonfly", "deleted", "2.2.1", true, 50)
	insert("rejected", "dragonfly", "rejected", "2.2.1", true, 50)
	insert("unknown", "dragonfly", "provisioning", "2.2.1", false, nil)

	usage, err = ReadLicenceUsage(t.Context(), o.store.Queries)
	require.NoError(t, err)
	assert.Equal(t, 8+12+8+8+8+6, usage.Used)
	assert.Equal(t, 4+8, usage.Reserved)
	ids, sum := []string{}, 0
	for _, instance := range usage.Instances {
		ids, sum = append(ids, instance.ID), sum+int(*instance.Vcpus)
	}
	assert.Equal(t, []string{shrunk, arriving, declined, grown, leaving, found}, ids, "the largest first, then by name")
	assert.Equal(t, usage.Used, sum)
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
