package gitops

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/manifest"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

const dragonflyFile = "clusters/kind/dragonfly/session-store.yaml"

func TestIndexing_AdoptsConsistentEdits(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	original := f.host.file(redisFile)
	f.host.push(map[string]string{redisFile: f.edited(t, shrink)})
	f.index(t)
	row := f.instance(t, id)
	assert.Equal(t, []any{2048, int32(2048), false, f.host.head}, []any{row.DesiredSpec.MemoryMb, *row.MemoryMb, row.ManifestDrift, *row.GitCommit})
	changes := f.foundInGit(t)
	require.Len(t, changes, 1)
	change := changes[0]
	assert.Equal(t, []any{"update", "merged", "auto", 4096, 2048, f.host.head},
		[]any{change.Type, change.Status, change.MergePolicy, change.SpecBefore.MemoryMb, change.SpecAfter.MemoryMb, *change.MergeCommit})
	assert.Nil(t, change.RequestedBy)
	assert.Contains(t, f.audited(t), "change_request.found_in_git")
	assert.Equal(t, f.TeamID, f.auditedTeam(t, "change_request.found_in_git"))

	// The cluster still has the previous settings, although the ID of the change is the same.
	f.deploy(t, id, original)
	f.run(t)
	assert.Equal(t, "merged", f.foundInGit(t)[0].Status)
	f.deploy(t, id, f.host.file(redisFile))
	f.run(t)
	assert.Equal(t, "applied", f.foundInGit(t)[0].Status)
	resized := f.resize(t, id)
	f.run(t)
	assert.Equal(t, "merged", f.change(t, resized).Status, "the Portal builds on what it has found")
}

func TestIndexing_NoticesInconsistentEdits(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	original := f.host.file(redisFile)
	f.host.push(map[string]string{redisFile: strings.Replace(original, "replicas: 3", "replicas: 5", 1)})
	require.NotEqual(t, original, f.host.file(redisFile))
	f.index(t)
	row := f.instance(t, id)
	assert.True(t, row.ManifestDrift)
	assert.Equal(t, 3, row.DesiredSpec.Replicas)
	assert.Empty(t, f.foundInGit(t))
	etag, err := instances.ETag(*row.DesiredSpec)
	require.NoError(t, err)
	_, err = db.InTx(t.Context(), f.store, func(tx *db.Tx) (instances.Submission, error) {
		return f.provisioner.Update(t.Context(), tx, f.member, row, etag, instances.Change{MemoryMb: new(8192)})
	})
	var refusal *problem.Error
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, problem.CodeManifestDrift, refusal.Code)

	f.host.push(map[string]string{redisFile: original})
	f.index(t)
	assert.False(t, f.instance(t, id).ManifestDrift)
}

func TestIndexing_KnowsTheFilesOfAnotherRelease(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.host.push(map[string]string{redisFile: f.writtenByAnotherRelease(t, f.host.file(redisFile))})
	f.index(t)
	row := f.instance(t, id)
	assert.False(t, row.ManifestDrift)
	assert.NotNil(t, row.RenderInputs, "what it was rendered from before")

	f.host.push(map[string]string{redisFile: f.host.file(redisFile) + "# mine\n"})
	f.index(t)
	assert.True(t, f.instance(t, id).ManifestDrift)
}

// What a file was rendered from does not change when the settings of the environment do.
func TestIndexing_KnowsWhatAFileWasRenderedFrom(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	dbtest.Execute(t, f.store, `UPDATE environments SET settings = jsonb_set(settings, '{redis,cpuRequestMillis}', '1234')`)
	f.index(t)
	assert.False(t, f.instance(t, id).ManifestDrift)
	dbtest.Execute(t, f.store, `UPDATE instances SET render_inputs = NULL`)
	f.reindex(t)
	row := f.instance(t, id)
	assert.False(t, row.ManifestDrift, "the change request knows")
	assert.NotEqual(t, 1234, row.RenderInputs.Settings.Redis.CPURequestMillis)
	f.host.push(map[string]string{redisFile: f.edited(t, shrink)}) // With the new settings.
	f.index(t)
	row = f.instance(t, id)
	assert.False(t, row.ManifestDrift)
	assert.Equal(t, 1234, row.RenderInputs.Settings.Redis.CPURequestMillis)
}

// Nor does it after a rebuild, when there is no change request to ask.
func TestIndexing_RemembersWhatAFileWasRenderedFrom(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	dbtest.Execute(t, f.store, `TRUNCATE instances, change_requests, git_state CASCADE`)
	f.index(t)
	dbtest.Execute(t, f.store, `UPDATE environments SET settings = jsonb_set(settings, '{redis,cpuRequestMillis}', '1234')`)
	f.reindex(t)
	assert.False(t, f.instance(t, id).ManifestDrift)
}

// The file has the ID and the settings of a change request that was merged before.
func TestIndexing_RecordsThatAnEditWasReverted(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.resize(t, id)
	f.run(t)
	f.index(t)
	original := f.host.file(redisFile)
	f.host.push(map[string]string{redisFile: f.edited(t, shrink)})
	f.index(t)
	f.host.push(map[string]string{redisFile: original})
	f.index(t)
	assert.Equal(t, 8192, f.instance(t, id).DesiredSpec.MemoryMb)
	assert.Len(t, f.foundInGit(t), 2)
}

func TestIndexing_RecordsThatAChangeWasReverted(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	original := f.host.file(redisFile)
	resized := f.resize(t, id)
	f.run(t)
	f.index(t)
	f.host.push(map[string]string{redisFile: original})
	f.index(t)
	assert.Equal(t, 4096, f.instance(t, id).DesiredSpec.MemoryMb)
	require.Len(t, f.foundInGit(t), 1)
	f.deploy(t, id, original)
	f.run(t)
	f.run(t)
	assert.Equal(t, []string{"applied", "applied"}, []string{f.foundInGit(t)[0].Status, f.change(t, resized).Status},
		"the reverted change does not wait forever")
}

func TestIndexing_Forget(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	original := f.host.file(redisFile)
	f.host.push(map[string]string{redisFile: ""})
	f.index(t)
	f.index(t)
	row := f.instance(t, id)
	assert.Equal(t, []any{"deleting", false}, []any{row.Status, row.GitPresent})
	require.Len(t, f.foundInGit(t), 1)
	assert.Equal(t, "delete", f.foundInGit(t)[0].Type)

	// Somebody thinks better of it.
	f.host.push(map[string]string{redisFile: original})
	f.index(t)
	row = f.instance(t, id)
	assert.Equal(t, []any{"ready", true}, []any{row.Status, row.GitPresent})
	changes := f.foundInGit(t)
	require.Len(t, changes, 2)
	assert.Equal(t, []string{"superseded", "create"}, []string{changes[0].Status, changes[1].Type})

	f.host.push(map[string]string{redisFile: ""})
	f.index(t)
	dbtest.Execute(t, f.store, `UPDATE instances SET observed = NULL`)
	f.run(t)
	assert.Equal(t, "deleted", f.instance(t, id).Status)
	f.host.push(map[string]string{redisFile: original})
	f.index(t)
	assert.Equal(t, "deleted", f.instance(t, id).Status)
	assert.Contains(t, f.warnings(t)[redisFile], "was deleted")
}

func TestIndexing_Forget_LeavesADeletionOfThePortalToTheWorker(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	f.requireApproval(t)
	removed := f.delete(t, id)
	f.run(t)
	f.host.merge(2)
	f.index(t)
	assert.False(t, f.instance(t, id).GitPresent)
	assert.Empty(t, f.foundInGit(t))
	f.run(t)
	assert.Equal(t, "merged", f.change(t, removed).Status)
	assert.Equal(t, "deleting", f.instance(t, id).Status)
}

func TestIndexing_FollowsRenamedFiles(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	f.host.push(map[string]string{redisFile: "", "clusters/kind/redis/shop.yaml": f.host.file(redisFile)})
	f.index(t)
	row := f.instance(t, id)
	assert.Equal(t, []any{"clusters/kind/redis/shop.yaml", true, "ready"}, []any{*row.GitPath, row.GitPresent, row.Status})
	assert.Empty(t, f.foundInGit(t))

	// Its place may be taken at the same time.
	spec := instancespectest.RedisSpec()
	spec.Name = "another"
	f.host.push(map[string]string{
		redisFile: f.host.file("clusters/kind/redis/shop.yaml"), "clusters/kind/redis/shop.yaml": f.render(t, spec, manifest.RenderMeta{InstanceID: naming.NewID()}),
	})
	f.index(t)
	assert.Equal(t, redisFile, *f.instance(t, id).GitPath)
	assert.Empty(t, f.warnings(t))
}

func TestIndexing_AdoptsNewFiles(t *testing.T) {
	f := newFixture(t)
	id := naming.NewID()
	f.host.push(map[string]string{dragonflyFile: f.render(t, instancespectest.DragonflySpec(), manifest.RenderMeta{InstanceID: id})})
	listener, err := f.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = listener.Close(context.WithoutCancel(t.Context())) }()
	_, err = listener.Exec(t.Context(), "LISTEN "+string(events.ChannelChanges))
	require.NoError(t, err)
	f.index(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err = listener.WaitForNotification(ctx)
	require.NoError(t, err, "the worker has to find out when it arrives")
	row := f.instance(t, id)
	assert.Equal(t, []any{"dragonfly", "dragonfly", "provisioning", int32(8), false},
		[]any{row.Namespace, row.ResourceKind, row.Status, *row.Vcpus, row.ManifestDrift})
	assert.Empty(t, f.warnings(t))
}

// The team is part of what makes an instance visible, so that administrators have to know.
func TestIndexing_WarnsAboutAnUnknownOwner(t *testing.T) {
	f := newFixture(t)
	id, spec := naming.NewID(), instancespectest.RedisSpec()
	spec.Team, spec.CostCenter = "shop", "CC-1"
	f.host.push(map[string]string{redisFile: f.render(t, spec, manifest.RenderMeta{InstanceID: id})})
	f.index(t)
	row := f.instance(t, id)
	assert.Nil(t, row.TeamID)
	assert.Nil(t, row.CostCenterID)
	assert.Contains(t, f.warnings(t)[redisFile], `there is no team "shop"`)
	assert.Contains(t, f.warnings(t)[redisFile], `there is no cost center "CC-1"`)
	before, err := f.store.ListIndexerWarnings(t.Context())
	require.NoError(t, err)
	f.reindex(t)
	after, err := f.store.ListIndexerWarnings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, before, after, "it is the same warning")

	dbtest.Execute(t, f.store, `INSERT INTO teams (id, slug, name) VALUES ($1, 'shop', 'Shop')`, naming.NewID())
	dbtest.Execute(t, f.store, `INSERT INTO cost_centers (id, code, name) VALUES ($1, 'CC-1', 'Shop')`, naming.NewID())
	f.reindex(t)
	assert.NotNil(t, f.instance(t, id).TeamID)
	assert.Empty(t, f.warnings(t))
}

func TestIndexing_WarnsAboutFilesItCannotUse(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	f.index(t)
	const path = "clusters/kind/redis/xyz.yaml"
	redis := func(change func(spec *instancespec.InstanceSpec), meta manifest.RenderMeta) string {
		spec := instancespectest.RedisSpec()
		spec.Name = "xyz"
		content := f.render(t, spec, meta)
		before, err := instancespec.CanonicalJSON(spec)
		require.NoError(t, err)
		change(&spec)
		after, err := instancespec.CanonicalJSON(spec)
		require.NoError(t, err)
		require.Contains(t, content, string(before))
		return strings.Replace(content, string(before), string(after), 1)
	}
	same := func(*instancespec.InstanceSpec) {}
	dbtest.Execute(t, f.store, `INSERT INTO clusters (id, name, display_name) VALUES ($1, 'other', 'Other')`, naming.NewID())
	fresh := manifest.RenderMeta{InstanceID: naming.NewID()}
	for name, tt := range map[string]struct{ path, content, want string }{
		"no YAML": {path, "a: [", "cannot be read"},
		"no spec": {path, strings.ReplaceAll(redis(same, fresh), naming.AnnotationSpec, "x"), "is missing"},
		"no ID":   {path, redis(same, manifest.RenderMeta{}), "which instance it belongs to"},
		"unprintable": {path, redis(func(s *instancespec.InstanceSpec) {
			s.Redis, s.Config = nil, map[string]string{"\x00": "1"}
		}, fresh), "redis options"},
		"no namespace":        {path, strings.ReplaceAll(redis(same, fresh), "namespace: redis", "x: y"), "no namespace"},
		"unknown cluster":     {"clusters/moon/redis/xyz.yaml", redis(same, fresh), `no cluster "moon"`},
		"unknown environment": {path, redis(func(s *instancespec.InstanceSpec) { s.Environment = "moon" }, fresh), `no environment "moon"`},
		"other environment":   {"clusters/other/redis/xyz.yaml", redis(same, fresh), `The cluster "other" has no environment`},
		"other version":       {path, redis(func(s *instancespec.InstanceSpec) { s.SpecVersion = 2 }, fresh), "specVersion"},
		"other options":       {path, redis(func(s *instancespec.InstanceSpec) { s.Redis = nil }, fresh), "redis options"},
		"NUL":                 {path, redis(func(s *instancespec.InstanceSpec) { s.Config = map[string]string{"a": "\x00"} }, fresh), "database"},
		"another's ID":        {path, redis(same, manifest.RenderMeta{InstanceID: id}), "same instance as " + redisFile},
		"another name":        {redisFile, redis(same, manifest.RenderMeta{InstanceID: id}), "has the ID of the instance orders-cache"},
		"a copy":              {path, f.host.file(redisFile), "same instance as " + redisFile},
		"another ID": {
			redisFile, strings.ReplaceAll(f.host.file(redisFile), id, fresh.InstanceID), "but not this ID",
		},
	} {
		head, before := f.host.head, f.instance(t, id)
		f.host.push(map[string]string{tt.path: tt.content})
		f.index(t)
		f.reindex(t)
		warnings := f.warnings(t)
		assert.Len(t, warnings, 1, name)
		assert.Contains(t, warnings[tt.path], tt.want, name)
		f.host.push(map[string]string{tt.path: f.host.commits[head][tt.path]})
		f.index(t)
		assert.Empty(t, f.warnings(t), "%s: the file is in order again", name)
		assert.Equal(t, before, f.instance(t, id), name)
	}
	assert.Empty(t, f.foundInGit(t))
}

// What an Agent has reported is not sent again when nothing changes.
func TestIndexing_KeepsWhatWasObserved(t *testing.T) {
	f := newFixture(t)
	for _, isSameID := range []bool{false, true} {
		id, observed := naming.NewID(), naming.NewID()
		if isSameID {
			observed = id
		}
		dbtest.Execute(t, f.store, `TRUNCATE instances, change_requests, git_state CASCADE`)
		dbtest.Execute(t, f.store, `INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, observed, observed_at, observed_uid)
			VALUES ($1, $2, 'redis', 'orders-cache', 'redis', 'redis_instance', false, 'ready', $3::jsonb, now(), 'uid')`, observed, f.ClusterID, `{"ref": {"kind": "RESOURCE_KIND_REDIS_INSTANCE", "namespace": "redis", "name": "orders-cache", "uid": "uid"},
			"phase": "PHASE_READY", "annotations": {"`+naming.AnnotationInstanceID+`": "`+id+`"}}`)
		f.host.push(map[string]string{redisFile: f.render(t, instancespectest.RedisSpec(), manifest.RenderMeta{InstanceID: id})})
		f.index(t)
		row := f.instance(t, id)
		assert.Equal(t, []any{true, "ready", "uid", f.EnvironmentID, "spec"}, []any{row.Managed, row.Status, *row.ObservedUID, *row.EnvironmentID, row.TeamSource})
		if !isSameID {
			assert.Equal(t, "deleted", f.instance(t, observed).Status)
		}
	}
}

// After the restore of an older backup, the Portal knows an instance that was deleted since. Its
// team must not get the one of another team that has the name now.
func TestIndexing_NoticesASuccessor(t *testing.T) {
	f := newFixture(t)
	old := f.provision(t)
	open := f.resize(t, old)
	f.index(t)
	id := naming.NewID()
	spec := instancespectest.RedisSpec()
	spec.MemoryMb = 2048
	f.host.push(map[string]string{redisFile: f.render(t, spec, manifest.RenderMeta{InstanceID: id})})
	f.index(t)
	assert.Contains(t, f.warnings(t)[redisFile], "but not this ID", "it may be a mistake")
	assert.Equal(t, "ready", f.instance(t, old).Status)

	f.report(t, id, "uid-of-the-successor")
	assert.Nil(t, f.instance(t, old).ObservedUID)
	f.index(t)
	assert.Empty(t, f.warnings(t))
	row := f.instance(t, id)
	assert.Equal(t, []any{"ready", "uid-of-the-successor", int32(2048)}, []any{row.Status, *row.ObservedUID, *row.MemoryMb})
	assert.Equal(t, "deleted", f.instance(t, old).Status)
	f.run(t)
	assert.Contains(t, *f.change(t, open).Error, "stale_base: ")
	assert.Contains(t, f.host.file(redisFile), id)
	assert.Equal(t, "deleted", f.instance(t, old).Status)
}

func TestIndexing_WarnsAboutAnotherNamespace(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	dbtest.Execute(t, f.store, `TRUNCATE instances, change_requests, git_state CASCADE`)
	dbtest.Execute(t, f.store, `UPDATE environments SET settings = jsonb_set(settings, '{redis,namespace}', '"elsewhere"')`)
	f.index(t)
	assert.Contains(t, f.warnings(t)[redisFile], "in the namespace redis, but its environment uses elsewhere")
	row := f.instance(t, id)
	etag, err := instances.ETag(*row.DesiredSpec)
	require.NoError(t, err)
	err = f.store.WithTx(t.Context(), func(tx *db.Tx) error {
		_, err := f.provisioner.Update(t.Context(), tx, f.member, row, etag, instances.Change{MemoryMb: new(8192)})
		return err
	})
	require.ErrorContains(t, err, "lose its data")

	dbtest.Execute(t, f.store, `UPDATE environments SET settings = jsonb_set(settings, '{redis,namespace}', '"redis"')`)
	f.index(t)
	assert.Empty(t, f.warnings(t), "the file is looked at again, although it is the same")
}
