package httpapi

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestChangeRequestsHandler_ListChangeRequests(t *testing.T) {
	r := start(t)
	body := newRequest(t, r)
	first := r.provision(t, member, body)
	body["name"] = "second"
	second := r.provision(t, administrator, body)
	r.execute(t, `UPDATE change_requests SET status = 'awaiting_approval'`)
	list := func(email, query string) []uuid.UUID {
		t.Helper()
		var found apigen.ChangeRequestList
		require.Equal(t, http.StatusOK, r.call(t, email, http.MethodGet, "/change-requests?"+query, nil, &found).status, query)
		ids := convert(found.Items, func(item apigen.ChangeRequest) uuid.UUID { return item.ID })
		if query != "pageSize=1" {
			assert.Len(t, ids, found.Total, query)
		} else {
			assert.Equal(t, 2, found.Total)
		}
		return ids
	}
	one, two := first.ChangeRequest.ID, second.ChangeRequest.ID
	nothing := uuid.NewString()
	for query, want := range map[string][]uuid.UUID{
		"":                             {two, one},
		"sort=createdAt":               {one, two},
		"pageSize=1":                   {two},
		"status=awaiting_approval":     {two, one},
		"status=pending&status=failed": {},
		"instanceId=" + first.Instance.ID.String(): {one},
		"teamId=" + body["teamId"].(string):        {two, one},
		"teamId=" + nothing:                        {},
		"environmentId=" + nothing:                 {},
		"requestedByMe=true":                       {two},
		"needsApproval=true":                       {one},
	} {
		assert.Equal(t, want, list(administrator, query), query)
	}
	assert.Equal(t, []uuid.UUID{two, one}, list(member, ""))
	assert.Equal(t, []uuid.UUID{one}, list(member, "requestedByMe=true"))
	assert.Empty(t, list(member, "needsApproval=true"))
	assert.Empty(t, list(stranger, ""))
	r.execute(t, `UPDATE change_requests SET approved_at = now()`)
	assert.Empty(t, list(administrator, "needsApproval=true"))
}

func TestChangeRequestsHandler_Approval(t *testing.T) {
	r := start(t)
	path := "/change-requests/" + r.provision(t, member, newRequest(t, r)).ChangeRequest.ID.String()
	r.refused(t, administrator, http.MethodPost, path+"/approve", object{}, http.StatusConflict)
	r.execute(t, `UPDATE change_requests SET status = 'awaiting_approval'`)
	r.refused(t, member, http.MethodPost, path+"/approve", object{}, http.StatusForbidden)
	r.refused(t, stranger, http.MethodPost, path+"/approve", object{}, http.StatusNotFound)
	r.refused(t, member, http.MethodPost, path+"/reject", object{"comment": "no"}, http.StatusForbidden)

	var view apigen.ChangeRequest
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, path, nil, &view).status)
	assert.True(t, view.Permissions.Approve)
	assert.Nil(t, view.Approval)
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPost, path+"/approve", object{"comment": "fine"}, &view).status)
	assert.Equal(t, administrator, view.Approval.By)
	assert.Equal(t, apigen.ChangeRequestStatusAwaitingApproval, view.Status)
	assert.False(t, view.Permissions.Approve)
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPost, path+"/reject", object{"comment": "no"}, &view).status)
	assert.Equal(t, apigen.ChangeRequestPendingActionReject, *view.PendingAction)
	assert.Equal(t, []string{"denied", "denied", "success"}, r.outcomes(t, "change.approve"), "also that of a stranger")
}

func TestChangeRequestsHandler_CancelAndRetry(t *testing.T) {
	r := start(t)
	path := "/change-requests/" + r.provision(t, member, newRequest(t, r)).ChangeRequest.ID.String()
	r.refused(t, stranger, http.MethodPost, path+"/cancel", nil, http.StatusNotFound)
	r.refused(t, member, http.MethodPost, path+"/retry", nil, http.StatusConflict)
	var view apigen.ChangeRequest
	require.Equal(t, http.StatusOK, r.call(t, member, http.MethodPost, path+"/cancel", nil, &view).status)
	assert.Equal(t, apigen.ChangeRequestStatusCancelled, view.Status)
	assert.Nil(t, view.PendingAction)
	r.refused(t, member, http.MethodPost, path+"/cancel", nil, http.StatusConflict)

	r.execute(t, `UPDATE change_requests SET status = 'failed'`)
	require.Equal(t, http.StatusOK, r.call(t, member, http.MethodGet, path, nil, &view).status)
	assert.True(t, view.Permissions.Retry)
	old := view.ID
	require.Equal(t, http.StatusAccepted, r.call(t, member, http.MethodPost, path+"/retry", nil, &view).status)
	assert.NotEqual(t, old, view.ID)
	assert.Equal(t, apigen.ErrorCodeNameTaken, r.refused(t, member, http.MethodPost, path+"/retry", nil, http.StatusConflict).Code)
}
