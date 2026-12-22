package httpapi

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestChangeRequestView_Render(t *testing.T) {
	admin := auth.Caller{Identity: auth.Identity{UserID: uuid.NewString(), IsAdmin: true}}
	merged := time.Now()
	row := dbgen.GetChangeRequestRow{
		ChangeRequest: dbgen.ChangeRequest{
			ID: uuid.NewString(), Type: "delete", Status: "merged", MergedAt: &merged, ApprovalSource: new("bitbucket"), PRID: new(int64(4)),
		},
		Instance: dbgen.Instance{ID: uuid.NewString()},
	}
	render := func(isDelayed bool) apigen.ChangeRequest {
		view, err := changeRequestView{row}.render(authz.NewPolicy(false), admin, func(time.Time) bool { return isDelayed })
		require.NoError(t, err)
		return view
	}
	view := render(true)
	assert.True(t, view.ApplyDelayed)
	assert.Equal(t, &apigen.ChangeRequestApproval{Source: "bitbucket", At: merged}, view.Approval)
	assert.Equal(t, int64(4), view.PullRequest.ID)
	assert.Equal(t, [4]bool{}, [4]bool{view.Permissions.Approve, view.Permissions.Reject, view.Permissions.Cancel, view.Permissions.Retry})
	assert.False(t, render(false).ApplyDelayed)
	row.ChangeRequest.Status = "applied"
	assert.False(t, render(true).ApplyDelayed)

	row.ChangeRequest.Status = "awaiting_approval"
	view = render(false)
	assert.Equal(t, [4]bool{true, true, true, false}, [4]bool{view.Permissions.Approve, view.Permissions.Reject, view.Permissions.Cancel, view.Permissions.Retry})
	row.ChangeRequest.RequestedAction = new("cancel")
	view = render(false)
	assert.Equal(t, [4]bool{}, [4]bool{view.Permissions.Approve, view.Permissions.Reject, view.Permissions.Cancel, view.Permissions.Retry})
	row.ChangeRequest.RequestedAction, row.ChangeRequest.RequestedBy = nil, &admin.UserID
	view = render(false)
	assert.Equal(t, [4]bool{false, false, true, false}, [4]bool{view.Permissions.Approve, view.Permissions.Reject, view.Permissions.Cancel, view.Permissions.Retry})
}
