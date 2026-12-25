package gitops

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// awaitApproval returns a change request whose pull request waits for approval.
func awaitApproval(t *testing.T, f *fixture) instances.Submission {
	t.Helper()
	f.requireApproval(t)
	submission := f.create(t)
	f.run(t)
	require.Equal(t, "awaiting_approval", f.change(t, submission).Status)
	return submission
}

func TestReview_Run_ApprovalOnTheGitHost(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	assert.Equal(t, []string{"alice"}, f.host.opened[0].Reviewers)
	pull := f.host.pulls[1]
	pull.Approvers = []Reviewer{{Slug: "dev", Email: "DEV@example.com"}, {Slug: "ghost"}}
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, "awaiting_approval", change.Status)
	assert.Equal(t, "approved by dev, ghost, who may not approve this change in Nanaki", *change.MergeBlockedReason)
	pull.Approvers = append(pull.Approvers, Reviewer{Slug: "boss", Email: "Admin@Example.com"})
	pull.NeedsWork = []Reviewer{{Slug: "carl"}}
	f.run(t)
	assert.Equal(t, "changes requested by carl", *f.change(t, submission).MergeBlockedReason)
	pull.NeedsWork = nil
	f.run(t)
	change = f.change(t, submission)
	assert.Equal(t, []string{"merged", "bitbucket", "boss"}, []string{change.Status, *change.ApprovalSource, *change.BitbucketApprover})
	assert.Nil(t, change.MergeBlockedReason)
}

func TestReview_Run_NobodyApprovesTheirOwnChange(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	dbtest.Execute(t, f.store, `UPDATE change_requests SET requested_by = $1`, f.AdminID)
	f.host.pulls[1].Approvers = []Reviewer{{Slug: "boss", Email: "admin@example.com"}}
	f.run(t)
	assert.Equal(t, "awaiting_approval", f.change(t, submission).Status)
}

func TestReview_Run_DecidedOnTheGitHost(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	f.host.merge(1)
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, []string{"merged", "bitbucket"}, []string{change.Status, *change.ApprovalSource})
	assert.Nil(t, change.BitbucketApprover)
	assert.Empty(t, f.host.branches)

	for code, decide := range map[string]func(host *fakeHost){
		"pull_request_declined": func(host *fakeHost) { host.pulls[1].State = PullRequestDeclined },
		"pull_request_deleted":  func(host *fakeHost) { delete(host.pulls, 1) },
	} {
		f := newFixture(t)
		submission := awaitApproval(t, f)
		decide(f.host)
		f.run(t)
		change := f.change(t, submission)
		assert.Equal(t, "declined", change.Status)
		assert.Contains(t, *change.Error, code)
		assert.Empty(t, f.host.branches)
		assert.Equal(t, "rejected", f.instance(t, submission.InstanceID).Status)
	}
}

func TestReview_Run_Conflicts(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	dbtest.Execute(t, f.store, `UPDATE change_requests SET approved_at = now(), approved_by = $1, approval_source = 'portal'`, f.AdminID)
	f.host.conflicted = true
	f.host.before["Decline"] = func() { f.host.conflicted = false }
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, []any{"merged", int32(1), "portal", int64(2)}, []any{change.Status, change.Conflicts, *change.ApprovalSource, *change.PRID})
	assert.Equal(t, PullRequestDeclined, f.host.pulls[1].State)

	resized := f.resize(t, submission.InstanceID)
	dbtest.Execute(t, f.store, `UPDATE change_requests SET merge_policy = 'auto'`)
	f.host.conflicted = true
	f.run(t)
	change = f.change(t, resized)
	assert.Equal(t, "failed", change.Status)
	assert.Contains(t, f.audited(t), "change_request.failed (error)")
	assert.Contains(t, *change.Error, "merge_conflict: ")
	assert.Len(t, f.host.pulls, 5)
	assert.Empty(t, f.host.branches)
}

// The pull request is declined then, but not by somebody who does not want the change.
func TestReview_Run_CrashWhileReplacingThePullRequest(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	dbtest.Execute(t, f.store, `UPDATE change_requests SET approved_at = now(), approved_by = $1, approval_source = 'portal'`, f.AdminID)
	f.host.conflicted = true
	f.host.broken["DeleteRemoteBranch"] = errUnavailable
	f.run(t)
	assert.Equal(t, PullRequestDeclined, f.host.pulls[1].State)
	assert.Equal(t, "awaiting_approval", f.change(t, submission).Status)

	delete(f.host.broken, "DeleteRemoteBranch")
	f.host.conflicted = false
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, []any{"merged", "portal", int64(2)}, []any{change.Status, *change.ApprovalSource, *change.PRID})
}

func TestReview_Run_ForeignCommitsAreNotMerged(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	f.host.pulls[1].Head = f.host.commit(f.host.pulls[1].Head, map[string]string{"evil": "yes"})
	f.host.broken["Sync"] = errUnavailable
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, "pending", change.Status)
	assert.Nil(t, change.PRID, "this pull request is history")
	delete(f.host.broken, "Sync")
	f.run(t)
	change = f.change(t, submission)
	assert.Equal(t, []any{"awaiting_approval", int64(2)}, []any{change.Status, *change.PRID})
	assert.Equal(t, []string{"The branch was changed outside Nanaki."}, f.host.comments)
}

func TestReview_Run_Vetoes(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.host.vetoes = []string{"the build failed", "no tasks"}
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, []string{"pr_open", "the build failed; no tasks"}, []string{change.Status, *change.MergeBlockedReason})
	f.host.vetoes = nil
	f.run(t)
	assert.Equal(t, "merged", f.change(t, submission).Status)
}

func TestReview_Run_LooksAgainIfOutOfDate(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	pull := f.host.pulls[1]
	pull.Approvers = []Reviewer{{Slug: "boss", Email: "admin@example.com"}}
	f.host.before["Merge"] = func() {
		pull.Version++
		pull.NeedsWork = []Reviewer{{Slug: "carl"}}
	}
	f.run(t)
	assert.Zero(t, f.change(t, submission).Attempts, "this is no error")
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, "awaiting_approval", change.Status)
	assert.Equal(t, "changes requested by carl", *change.MergeBlockedReason)
}

func TestReview_Run_CancelledJustBeforeTheMerge(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.host.before["Mergeability"] = func() { require.NoError(t, cancel(t, f, submission)) }
	f.run(t)
	assert.Equal(t, "cancelled", f.change(t, submission).Status)
	assert.Empty(t, f.host.messages)
}

func TestReview_Run_NameInUse(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	f.report(t, "", "uid-of-another")
	f.run(t)
	assert.Contains(t, *f.change(t, submission).Error, "name_in_use: ")
	assert.Equal(t, PullRequestDeclined, f.host.pulls[1].State, "nobody can merge it on the Git host")
	assert.Empty(t, f.host.branches)

	// Somebody was faster.
	other := newFixture(t)
	submission = awaitApproval(t, other)
	other.report(t, "", "uid-of-another")
	other.host.before["Get"] = func() { other.host.before["Get"] = func() { other.host.merge(1) } }
	other.run(t)
	assert.Equal(t, "merged", other.change(t, submission).Status)
}
