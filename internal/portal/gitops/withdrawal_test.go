package gitops

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

func TestWithdrawal_Run_MergedBefore(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	require.NoError(t, cancel(t, f, submission))
	f.host.merge(1)
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, "merged", change.Status)
	assert.Nil(t, change.RequestedAction)
	assert.True(t, f.instance(t, submission.InstanceID).GitPresent)
}

func TestWithdrawal_Run_TriesAgain(t *testing.T) {
	f := newFixture(t)
	submission := awaitApproval(t, f)
	dbtest.Execute(t, f.store, `UPDATE change_requests SET merge_blocked_reason = 'nobody likes it'`)
	require.NoError(t, cancel(t, f, submission))
	f.host.broken["DeleteRemoteBranch"] = errUnavailable
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, []string{"awaiting_approval", "cancel"}, []string{change.Status, *change.RequestedAction})
	delete(f.host.broken, "DeleteRemoteBranch")
	f.run(t)
	change = f.change(t, submission)
	assert.Equal(t, "cancelled", change.Status)
	assert.Nil(t, change.MergeBlockedReason)
	assert.Len(t, f.host.comments, 1)
}
