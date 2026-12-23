package integration

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/manifest"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

const ordersFile = "clusters/" + clusterName + "/redis/orders-cache.yaml"

// SPEC §21, WP-44: what people do in the fleet repository.
func TestDrift(t *testing.T) {
	l := newLandscape(t)
	id := l.provision(t).InstanceID
	original := l.file(ordersFile)

	// Only the manifest is edited. Nanaki cannot change the instance until that is undone.
	l.remote.Commit("main", map[string]string{ordersFile: strings.Replace(original, "replicas: 3", "replicas: 5", 1)})
	l.eventually(t, id, func(c *assert.CollectT, row dbgen.Instance) { assert.True(c, row.ManifestDrift) })
	l.remote.Commit("main", map[string]string{ordersFile: original})
	l.eventually(t, id, func(c *assert.CollectT, row dbgen.Instance) { assert.False(c, row.ManifestDrift) })
	assert.Equal(t, []string{"create portal applied"}, l.changes(t))

	// Somebody changes the settings and the manifest together.
	row, err := l.store.GetInstance(t.Context(), id)
	require.NoError(t, err)
	parsed, err := manifest.Parse([]byte(original))
	require.NoError(t, err)
	parsed.Spec.MemoryMb = 8192
	edited, err := manifest.Render(*parsed.Spec, row.Instance.RenderInputs.Settings, row.Instance.RenderInputs.Version, parsed.Meta())
	require.NoError(t, err)
	l.remote.Commit("main", map[string]string{ordersFile: string(edited)})
	l.eventually(t, id, func(c *assert.CollectT, row dbgen.Instance) {
		assert.Equal(c, 8192, row.DesiredSpec.MemoryMb)
		assert.False(c, row.ManifestDrift)
	})
	l.eventuallyChanges(t, "create portal applied", "update git merged")
	l.arrive(t)
	l.eventuallyChanges(t, "create portal applied", "update git applied")

	// Somebody deletes the file.
	l.remote.Commit("main", map[string]string{ordersFile: ""})
	l.eventually(t, id, func(c *assert.CollectT, row dbgen.Instance) { assert.Equal(c, "deleting", row.Status) })
	object := l.deployed(t, string(edited))
	require.NoError(t, l.kube.Delete(t.Context(), object))
	l.eventuallyChanges(t, "create portal applied", "update git applied", "delete git applied")
	l.eventually(t, id, func(c *assert.CollectT, row dbgen.Instance) { assert.Equal(c, "deleted", row.Status) })
}

// SPEC §21, WP-44 and §13.11: the database is lost, and the catalog is all that was saved.
func TestRebuild(t *testing.T) {
	l := newLandscape(t)
	id := l.provision(t).InstanceID
	before, err := l.store.GetInstance(t.Context(), id)
	require.NoError(t, err)
	dbtest.Execute(t, l.store, `TRUNCATE instances, change_requests, git_state, indexer_warnings CASCADE`)

	l.eventually(t, id, func(c *assert.CollectT, row dbgen.Instance) {
		assert.True(c, row.Managed && row.GitPresent && !row.ManifestDrift)
		assert.Equal(c, before.Instance.DesiredSpec, row.DesiredSpec)
		assert.Equal(c, before.Instance.TeamID, row.TeamID)
		assert.Equal(c, before.Instance.CostCenterID, row.CostCenterID)
		assert.Equal(c, before.Instance.GitPath, row.GitPath)
	})
	warnings, err := l.store.ListIndexerWarnings(t.Context())
	require.NoError(t, err)
	assert.Empty(t, warnings)

	// The Agent reports the instance when something about it changes, or it connects again.
	object := l.deployed(t, l.file(ordersFile))
	l.finish(t, object, map[string]any{"phase": "Ready", "observedGeneration": object.GetGeneration(), "readyReplicas": int64(2)})
	l.eventually(t, id, func(c *assert.CollectT, row dbgen.Instance) { assert.Equal(c, "ready", row.Status) })
	l.eventuallyChanges(t, "create git applied")

	// It can be changed like before.
	row, err := l.store.GetInstance(t.Context(), id)
	require.NoError(t, err)
	etag, err := instances.ETag(*row.Instance.DesiredSpec)
	require.NoError(t, err)
	resized := l.submit(t, func(tx *db.Tx) (instances.Submission, error) {
		return l.Update(t.Context(), tx, l.member, row.Instance, etag, instances.Change{MemoryMb: new(8192)})
	})
	l.await(t, resized, gitops.StatusMerged)
	l.arrive(t)
	l.await(t, resized, gitops.StatusApplied)
}
