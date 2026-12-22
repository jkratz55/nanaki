package gitops

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

type verb func(d Decision, ctx context.Context, tx *db.Tx, by audit.Source) error

func decide(t *testing.T, f *fixture, submission instances.Submission, by audit.Source, comment string, do verb) error {
	t.Helper()
	return f.store.WithTx(t.Context(), func(tx *db.Tx) error {
		row, err := tx.GetChangeRequest(t.Context(), submission.ChangeID)
		require.NoError(t, err)
		return do(Decision{Change: row.ChangeRequest, Instance: row.Instance, Comment: comment}, t.Context(), tx, by)
	})
}

func cancel(t *testing.T, f *fixture, submission instances.Submission) error {
	t.Helper()
	return decide(t, f, submission, f.member, "", Decision.Cancel)
}

func requireTooLate(t *testing.T, err error) {
	t.Helper()
	var refusal *problem.Error
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, problem.CodeInvalidState, refusal.Code)
}

func TestDecision_Approve(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	require.NoError(t, decide(t, f, submission, f.admin, "fine", Decision.Approve))
	requireTooLate(t, decide(t, f, submission, f.admin, "", Decision.Approve))
	require.NoError(t, f.Run(t.Context()), "it is due at once")
	change := f.change(t, submission)
	assert.Equal(t, []string{"merged", "portal", f.AdminID, "fine"},
		[]string{change.Status, *change.ApprovalSource, *change.ApprovedBy, *change.DecisionComment})
	assert.Equal(t, []string{`Approved in Nanaki by admin\@example.com`}, f.host.comments)
	requireTooLate(t, decide(t, f, submission, f.admin, "", Decision.Reject))
}

func TestDecision_Approve_NotWithoutPullRequest(t *testing.T) {
	f := newFixture(t)
	requireTooLate(t, decide(t, f, f.create(t), f.admin, "", Decision.Approve))
}

func TestDecision_Reject(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	require.NoError(t, decide(t, f, submission, f.admin, "too large", Decision.Reject))
	assert.Equal(t, "reject", *f.change(t, submission).RequestedAction)
	requireTooLate(t, decide(t, f, submission, f.admin, "", Decision.Approve))
	require.NoError(t, f.Run(t.Context()))
	change := f.change(t, submission)
	assert.Equal(t, []string{"declined", f.AdminID, "too large"}, []string{change.Status, *change.DecidedBy, *change.DecisionComment})
	assert.Nil(t, change.RequestedAction)
	assert.Equal(t, []string{`Rejected in Nanaki by admin\@example.com: too large`}, f.host.comments)
	assert.Empty(t, f.host.branches)
	assert.Equal(t, "rejected", f.instance(t, submission.InstanceID).Status)
}

func TestDecision_Cancel(t *testing.T) {
	f := newFixture(t)
	untouched := f.create(t)
	require.NoError(t, cancel(t, f, untouched))
	assert.Equal(t, "cancelled", f.change(t, untouched).Status)
	assert.NotNil(t, f.change(t, untouched).ClosedAt)
	assert.Equal(t, "rejected", f.instance(t, untouched.InstanceID).Status)
	requireTooLate(t, cancel(t, f, untouched))

	submission := awaitApproval(t, f)
	require.NoError(t, cancel(t, f, submission))
	requireTooLate(t, cancel(t, f, submission))
	require.NoError(t, f.Run(t.Context()))
	assert.Equal(t, "cancelled", f.change(t, submission).Status)
	assert.Equal(t, PullRequestDeclined, f.host.pulls[1].State)
}

func TestDecision_Cancel_WhileTheWorkerIsAtIt(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.host.before["PushBranch"] = func() { require.NoError(t, cancel(t, f, submission)) }
	require.NoError(t, f.Run(t.Context()))
	assert.Equal(t, "cancelled", f.change(t, submission).Status)
	assert.Equal(t, PullRequestDeclined, f.host.pulls[1].State)
	assert.Empty(t, f.host.branches)
	assert.Empty(t, f.host.file(redisFile))
}

func TestDecision_Cancel_NotOnceItIsMerged(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.run(t)
	requireTooLate(t, cancel(t, f, submission))
	dbtest.Execute(t, f.store, `UPDATE change_requests SET status = 'applied'`)
	requireTooLate(t, cancel(t, f, submission))
}
