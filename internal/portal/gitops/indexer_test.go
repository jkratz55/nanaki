package gitops

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

func shrink(spec *instancespec.InstanceSpec) { spec.MemoryMb = 2048 }

func TestIndexer_Run_LeavesAloneWhatTheWorkerHasDone(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	before := f.instance(t, id)
	f.index(t)
	f.index(t)
	f.reindex(t)
	assert.Equal(t, before, f.instance(t, id), "not even updated_at changes")
	assert.Empty(t, f.foundInGit(t))
	state := f.state(t)
	assert.Equal(t, []string{f.host.head, f.host.head}, []string{*state.Head, *state.IndexedCommit})
	assert.NotNil(t, state.IndexedAt)
	assert.InDelta(t, time.Now().Unix(), testutil.ToFloat64(f.indexer.success), 60)
}

// SPEC §13.11.
func TestIndexer_Run_RebuildsALostDatabase(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	before := f.instance(t, id)
	dbtest.Execute(t, f.store, `TRUNCATE instances, change_requests, git_state CASCADE`)

	f.index(t)
	after := f.instance(t, id)
	assert.Equal(t, before.DesiredSpec, after.DesiredSpec)
	assert.Equal(t, before.RenderInputs, after.RenderInputs)
	assert.Equal(t, []any{true, true, false, redisFile, "provisioning", f.TeamID, f.CostCenterID, f.EnvironmentID, "redis", int32(4096)}, []any{
		after.Managed, after.GitPresent, after.ManifestDrift, *after.GitPath, after.Status, *after.TeamID, *after.CostCenterID,
		*after.EnvironmentID, after.Namespace, *after.MemoryMb,
	})
	changes := f.foundInGit(t)
	require.Len(t, changes, 1)
	assert.Equal(t, []string{"create", "merged", f.host.head}, []string{changes[0].Type, changes[0].Status, *changes[0].MergeCommit})
	assert.Empty(t, f.warnings(t))
	f.resize(t, id) // It can be changed like before.
	f.run(t)
	assert.Contains(t, f.host.file(redisFile), `"memoryMb":8192`)
}

func TestIndexer_Run_ReadsAllFilesIfTheHistoryWasRewritten(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	indexed := f.host.head
	f.host.push(map[string]string{redisFile: f.edited(t, shrink)})
	delete(f.host.commits, indexed)
	f.index(t)
	assert.Equal(t, 2048, f.instance(t, id).DesiredSpec.MemoryMb)
}

func TestIndexer_Run_DoesNotBelieveThatEverythingIsGone(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	indexed, files := f.host.head, f.host.commits[f.host.head]
	f.host.push(map[string]string{redisFile: "", "clusters/kind/redis/_nanaki.yaml": ""})
	require.ErrorContains(t, f.indexer.Run(t.Context()), "gitops.basePath")
	state := f.state(t)
	assert.Equal(t, []string{f.host.head, indexed}, []string{*state.Head, *state.IndexedCommit})
	assert.Contains(t, *state.LastError, "has no files in clusters")
	require.NoError(t, f.store.ForgetIndexedCommit(t.Context()))
	require.ErrorContains(t, f.indexer.Run(t.Context()), "gitops.basePath", "nor when it reads everything")
	assert.Equal(t, []any{"ready", true}, []any{f.instance(t, id).Status, f.instance(t, id).GitPresent})

	f.host.push(files)
	f.index(t)
	assert.Nil(t, f.state(t).LastError)
}

func TestIndexer_Run_RecordsErrors(t *testing.T) {
	f := newFixture(t)
	f.host.broken["Sync"] = errUnavailable
	require.ErrorIs(t, f.indexer.Run(t.Context()), errUnavailable)
	assert.Equal(t, errUnavailable.Error(), *f.state(t).LastError)
	delete(f.host.broken, "Sync")
	f.index(t)
	assert.Nil(t, f.state(t).LastError)

	ctx, cancel := context.WithCancel(t.Context())
	f.host.before["Sync"], f.host.broken["Sync"] = cancel, context.Canceled
	require.Error(t, f.indexer.Run(ctx))
	assert.Nil(t, f.state(t).LastError, "the Portal was stopping")
}

func TestIndexer_Run_DoesNotForgetThatItIsToReadEverything(t *testing.T) {
	f := newFixture(t)
	f.provision(t)
	f.index(t)
	f.host.before["ChangedFiles"] = func() { require.NoError(t, f.store.ForgetIndexedCommit(t.Context())) }
	f.index(t)
	assert.Nil(t, f.state(t).IndexedCommit)
	f.index(t)
	assert.Equal(t, f.host.head, *f.state(t).IndexedCommit)
}

// The worker merges after the indexer has read the head.
func TestIndexer_Run_DoesNotGoBackBehindTheWorker(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	f.host.push(map[string]string{redisFile: f.edited(t, func(spec *instancespec.InstanceSpec) { spec.TLS = false })}) // The same.
	f.host.push(map[string]string{"clusters/kind/redis/other.yaml": "x"})
	f.resize(t, id)
	f.host.before["ListFiles"] = func() { f.run(t) }
	f.reindex(t)
	assert.Equal(t, 8192, f.instance(t, id).DesiredSpec.MemoryMb)
	assert.Empty(t, f.foundInGit(t))
	f.index(t)
	assert.Equal(t, 8192, f.instance(t, id).DesiredSpec.MemoryMb)
	assert.Empty(t, f.foundInGit(t))
}

// Somebody merges a pull request of the Portal and then edits the file, both before the
// worker looks at the pull request.
func TestIndexer_Run_KeepsWhatCameAfterAMerge(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	f.requireApproval(t)
	change := f.resize(t, id)
	f.run(t)
	require.Equal(t, "awaiting_approval", f.change(t, change).Status)

	f.host.merge(2)
	f.index(t)
	assert.Equal(t, 8192, f.instance(t, id).DesiredSpec.MemoryMb)
	assert.Empty(t, f.foundInGit(t), "it is the work of the Portal")
	f.host.push(map[string]string{redisFile: f.edited(t, shrink)})
	f.index(t)
	f.run(t)
	require.Equal(t, "merged", f.change(t, change).Status)
	f.index(t)
	assert.Equal(t, 2048, f.instance(t, id).DesiredSpec.MemoryMb)
	assert.NotEmpty(t, f.foundInGit(t))
}

// Both happen before anybody has looked.
func TestIndexer_Run_FindsAnEditOnTopOfAMerge(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	f.requireApproval(t)
	f.resize(t, id)
	f.run(t)
	f.host.merge(2)
	f.host.push(map[string]string{redisFile: f.edited(t, shrink)})
	f.index(t)
	assert.Equal(t, 2048, f.instance(t, id).DesiredSpec.MemoryMb)
	assert.Len(t, f.foundInGit(t), 1)
}

// The worker creates an instance after the indexer has read the head, where it is missing.
func TestIndexer_Run_DoesNotTakeANewInstanceForADeletedOne(t *testing.T) {
	f := newFixture(t)
	f.host.push(map[string]string{"clusters/kind/redis/README.md": "x"})
	created := f.create(t)
	f.host.before["ListFiles"] = func() { f.run(t) }
	f.index(t)
	require.Equal(t, "merged", f.change(t, created).Status)
	assert.True(t, f.instance(t, created.InstanceID).GitPresent)
	f.index(t)
	assert.True(t, f.instance(t, created.InstanceID).GitPresent)
	assert.Empty(t, f.foundInGit(t))
}
