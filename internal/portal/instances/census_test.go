package instances

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

func TestCensus(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	registry := prometheus.NewPedanticRegistry()
	census := NewCensus(o.store, config.DragonflyConfig{LicenseVCPULimit: 100}, registry)
	insert := func(name, engine, status string, managed bool, vcpus any) {
		dbtest.Execute(t, o.store, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, version, vcpus)
			VALUES (gen_random_uuid(), $1, $3::text, $2, $3::text, CASE $3::text WHEN 'redis' THEN 'redis_instance' ELSE 'dragonfly' END,
				$4, $5, '2.2.1', $6)`, o.ClusterID, name, engine, managed, status, vcpus)
	}
	insert("a", "redis", "ready", true, nil)
	insert("b", "redis", "ready", true, nil)
	insert("c", "redis", "ready", false, nil)
	insert("d", "dragonfly", "degraded", true, 8)
	insert("e", "redis", "deleted", true, nil)
	assert.Zero(t, testutil.CollectAndCount(census), "nothing is known yet")

	require.NoError(t, census.Job().Run(t.Context()))
	header := `
# HELP nanaki_portal_instances Instances by engine, status and whether Nanaki manages them. Every replica reports all of them.
# TYPE nanaki_portal_instances gauge
`
	require.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(header+`
nanaki_portal_instances{engine="dragonfly",managed="true",status="degraded"} 1
nanaki_portal_instances{engine="redis",managed="false",status="ready"} 1
nanaki_portal_instances{engine="redis",managed="true",status="ready"} 2
# HELP nanaki_portal_dragonfly_vcpus vCPUs that count toward the Dragonfly license (used), and how many there may be (limit). Every replica reports all of them.
# TYPE nanaki_portal_dragonfly_vcpus gauge
nanaki_portal_dragonfly_vcpus{kind="limit"} 100
nanaki_portal_dragonfly_vcpus{kind="used"} 8
`)))

	dbtest.Execute(t, o.store, `UPDATE instances SET status = 'deleted' WHERE engine = 'dragonfly' OR NOT managed`)
	require.NoError(t, census.Job().Run(t.Context()))
	assert.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(header+`
nanaki_portal_instances{engine="redis",managed="true",status="ready"} 2
`), "nanaki_portal_instances"), "nothing remains of a status that no instance has any more")
}

func TestCensus_WithoutALicenseLimit(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	registry := prometheus.NewPedanticRegistry()
	require.NoError(t, NewCensus(o.store, config.DragonflyConfig{}, registry).Job().Run(t.Context()))
	count, err := testutil.GatherAndCount(registry, "nanaki_portal_dragonfly_vcpus")
	require.NoError(t, err)
	assert.Zero(t, count)
}
