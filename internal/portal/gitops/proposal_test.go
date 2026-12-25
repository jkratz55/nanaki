package gitops

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

func TestProposal_Run_CrashAfterOpening(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.host.broken["Open"], f.host.broken["Merge"] = errUnavailable, errUnavailable // It does open the pull request.
	f.run(t)
	assert.Equal(t, "pending", f.change(t, submission).Status)
	delete(f.host.broken, "Open")
	f.run(t)
	assert.Equal(t, "pr_open", f.change(t, submission).Status)
	assert.Len(t, f.host.opened, 1, "the pull request is found again")

	// The same, but somebody merges it before the worker comes back.
	other := newFixture(t)
	submission = other.create(t)
	other.host.broken["Open"] = errUnavailable
	other.run(t)
	other.host.merge(1)
	other.run(t)
	change := other.change(t, submission)
	assert.Equal(t, []any{"merged", other.host.head}, []any{change.Status, *change.MergeCommit})
	assert.NotNil(t, other.instance(t, submission.InstanceID).RenderInputs)
	assert.Contains(t, other.audited(t), "change_request.nothing_to_do")
}

func TestProposal_Run_CrashBeforePushing(t *testing.T) {
	f := newFixture(t)
	submission := f.resize(t, f.provision(t))
	f.host.broken["PushBranch"] = errUnavailable
	f.run(t)
	assert.NotNil(t, f.change(t, submission).Branch)
	delete(f.host.broken, "PushBranch")
	f.run(t)
	assert.Equal(t, "merged", f.change(t, submission).Status)
	assert.Contains(t, f.host.file(redisFile), `"memoryMb":8192`, "the old file is not taken for the new one")
}

func TestProposal_Run_RemovesLeftovers(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.host.broken["Open"] = errUnavailable
	f.run(t)
	f.host.pulls[1].Head = "somebody else's commit"
	delete(f.host.broken, "Open")
	f.run(t)
	assert.Equal(t, PullRequestDeclined, f.host.pulls[1].State)
	assert.Equal(t, PullRequestMerged, f.host.pulls[2].State)
	change := f.change(t, submission)
	assert.Equal(t, "merged", change.Status)
	assert.Zero(t, change.Conflicts)
	assert.Empty(t, f.host.opened[1].Reviewers, "nobody has to approve this")
}

func TestProposal_Run_StaleBase(t *testing.T) {
	for name, edit := range map[string]func(file string) string{
		"spec":     func(file string) string { return strings.Replace(file, `"replicas":3`, `"replicas":5`, 1) },
		"no spec":  func(string) string { return "kind: ConfigMap" },
		"no files": func(string) string { return "" },
	} {
		f := newFixture(t)
		id := f.provision(t)
		submission := f.resize(t, id)
		f.host.push(map[string]string{redisFile: edit(f.host.file(redisFile))})
		f.run(t)
		change := f.change(t, submission)
		assert.Equal(t, "failed", change.Status, name)
		assert.Contains(t, *change.Error, "stale_base: ", name)
		assert.Equal(t, 4096, f.instance(t, id).DesiredSpec.MemoryMb, name)
	}
}

func TestProposal_Run_ManualEdits(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	submission := f.resize(t, id)
	f.host.push(map[string]string{redisFile: f.host.file(redisFile) + "# mine\n"})
	f.run(t)
	assert.Contains(t, *f.change(t, submission).Error, "manifest_drift: ")
	assert.True(t, f.instance(t, id).ManifestDrift, "so that people are asked next time")

	again := f.submit(t, func(tx *db.Tx) (instances.Submission, error) {
		row := f.instance(t, id)
		etag, err := instances.ETag(*row.DesiredSpec)
		require.NoError(t, err)
		return f.provisioner.Update(t.Context(), tx, f.member, row, etag, instances.Change{OverwriteManualEdits: true})
	})
	f.run(t)
	assert.Equal(t, "merged", f.change(t, again).Status)
	assert.NotContains(t, f.host.file(redisFile), "# mine")
	assert.False(t, f.instance(t, id).ManifestDrift)
}

func TestProposal_Run_RenderAgain(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	require.NotContains(t, f.host.file(redisFile), "observability")
	dbtest.Execute(t, f.store,
		`UPDATE environments SET settings = jsonb_set(settings, '{networkPolicy,monitoringNamespaces}', '["observability"]')`)
	submission := f.submit(t, func(tx *db.Tx) (instances.Submission, error) {
		row := f.instance(t, id)
		etag, err := instances.ETag(*row.DesiredSpec)
		require.NoError(t, err)
		return f.provisioner.Update(t.Context(), tx, f.member, row, etag, instances.Change{RenderAgain: true})
	})
	f.run(t)
	assert.Equal(t, "merged", f.change(t, submission).Status)
	assert.Contains(t, f.host.file(redisFile), "observability")
}

// Otherwise people would have to confirm after every update of Nanaki that their edits are
// to be overwritten, although there are none.
func TestProposal_Run_FileOfAnotherRelease(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	submission := f.resize(t, id)
	f.host.push(map[string]string{redisFile: f.writtenByAnotherRelease(t, f.host.file(redisFile))})
	f.run(t)
	assert.Equal(t, "merged", f.change(t, submission).Status)
	assert.NotContains(t, f.host.file(redisFile), "another: release")
}

func TestProposal_Run_FileOfAnotherInstance(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.host.push(map[string]string{redisFile: "something"})
	f.run(t)
	assert.Contains(t, *f.change(t, submission).Error, "file_exists: ")
	assert.Equal(t, "rejected", f.instance(t, submission.InstanceID).Status)
	assert.Equal(t, "something", f.host.file(redisFile))
}

func TestProposal_Run_DeletedAlready(t *testing.T) {
	f := newFixture(t)
	submission := f.delete(t, f.provision(t))
	f.host.push(map[string]string{redisFile: ""})
	f.run(t)
	assert.Equal(t, "merged", f.change(t, submission).Status)
	assert.Len(t, f.host.pulls, 1)
	assert.Equal(t, "deleting", f.instance(t, submission.InstanceID).Status)
}

func TestProposal_Run_VersionGone(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	dbtest.Execute(t, f.store, `DELETE FROM versions WHERE version = '8.12.2'`)
	f.run(t)
	assert.Contains(t, *f.change(t, submission).Error, "render_failed: Version 8.12.2")
}

func TestProposal_Undo_WhenClosedMeanwhile(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.host.before["Open"] = func() {
		dbtest.Execute(t, f.store, `UPDATE change_requests SET status = 'cancelled', closed_at = now()`)
	}
	f.run(t)
	assert.Equal(t, "cancelled", f.change(t, submission).Status)
	assert.Equal(t, PullRequestDeclined, f.host.pulls[1].State)
	assert.Empty(t, f.host.branches)

	// Another replica that goes on with it needs the pull request.
	other := newFixture(t)
	other.create(t)
	other.host.before["Open"] = func() {
		dbtest.Execute(t, other.store, `UPDATE change_requests SET locked_by = 'replica-2', locked_until = now() + interval '1 minute'`)
	}
	other.run(t)
	assert.Equal(t, PullRequestOpen, other.host.pulls[1].State)
}

func TestProposal_Run_NameInUse(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.report(t, "", "uid-of-another")
	f.run(t)
	assert.Contains(t, *f.change(t, submission).Error, "name_in_use: ")
	assert.Empty(t, f.host.pulls)
	assert.Equal(t, "rejected", f.instance(t, submission.InstanceID).Status)
	assert.Nil(t, f.instance(t, submission.InstanceID).ForeignObserved)
	rows, err := f.store.ListInstances(t.Context(), dbgen.ListInstancesParams{Everything: true, MaxRows: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1, "now that nobody else has the name, people see what has it")
	assert.Equal(t, []any{false, "ready", "uid-of-another"}, []any{rows[0].Instance.Managed, rows[0].Instance.Status, *rows[0].Instance.ObservedUID})
}

func TestProposal_Run_FileHasAnotherID(t *testing.T) {
	f := newFixture(t)
	id := f.provision(t)
	submission := f.delete(t, id)
	f.host.push(map[string]string{redisFile: strings.ReplaceAll(f.host.file(redisFile), id, naming.NewID())})
	f.run(t)
	assert.Contains(t, *f.change(t, submission).Error, "stale_base: ", "that instance is not to be deleted")
}

func TestProposal_Run_AnotherNamespace(t *testing.T) {
	f := newFixture(t)
	submission := f.resize(t, f.provision(t))
	dbtest.Execute(t, f.store, `UPDATE environments SET settings = jsonb_set(settings, '{redis,namespace}', '"elsewhere"')`)
	f.run(t)
	assert.Contains(t, *f.change(t, submission).Error, "render_failed: ")
	assert.Contains(t, f.host.file(redisFile), "namespace: redis\n")
}
