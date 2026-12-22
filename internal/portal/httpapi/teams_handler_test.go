package httpapi

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestTeamsHandler_Visibility(t *testing.T) {
	r := start(t)
	r.create(t, "/teams", object{"slug": "billing", "name": "Billing"})
	id := r.create(t, "/teams", object{"slug": "payments", "name": "Payments"})
	member := object{"email": "ada@example.com", "role": "member"}
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPost, "/teams/"+id+"/members", member, nil).status)

	var list apigen.TeamList
	r.call(t, "ada@example.com", http.MethodGet, "/teams", nil, &list)
	require.Len(t, list.Items, 1, "only their own")
	assert.Equal(t, "payments", list.Items[0].Slug)
	assert.Equal(t, 1, list.Items[0].MemberCount)
	assert.Equal(t, apigen.TeamRole("member"), *list.Items[0].MyRole)
	r.call(t, administrator, http.MethodGet, "/teams", nil, &list)
	assert.Equal(t, 2, list.Total)
	assert.Nil(t, list.Items[0].MyRole)
	r.call(t, "eve@example.com", http.MethodGet, "/teams", nil, &list)
	assert.Empty(t, list.Items)

	var team apigen.TeamDetail
	require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/teams/"+id, nil, &team).status)
	require.Len(t, team.Members, 1)
	assert.Equal(t, "ada@example.com", team.Members[0].Email)
	assert.False(t, team.Members[0].Pending)

	// Others do not learn that the team exists.
	hidden := r.refused(t, "eve@example.com", http.MethodGet, "/teams/"+id, nil, http.StatusNotFound)
	missing := r.refused(t, "eve@example.com", http.MethodGet, "/teams/"+uuid.NewString(), nil, http.StatusNotFound)
	assert.Equal(t, missing.Message, hidden.Message)
	r.refused(t, "eve@example.com", http.MethodPost, "/teams/"+id+"/members", member, http.StatusNotFound)
	r.refused(t, administrator, http.MethodGet, "/teams/"+uuid.NewString(), nil, http.StatusNotFound)
}

func TestTeamsHandler_Members(t *testing.T) {
	r := start(t)
	path := "/teams/" + r.create(t, "/teams", object{"slug": "payments", "name": "Payments"})
	add := func(by, email, role string, target any) int {
		return r.call(t, by, http.MethodPost, path+"/members", object{"email": email, "role": role}, target).status
	}
	require.Equal(t, http.StatusOK, add(administrator, "ada@example.com", "owner", nil))
	var grace apigen.TeamMember
	require.Equal(t, http.StatusOK, add("ada@example.com", "grace@example.com", "member", &grace))
	assert.True(t, grace.Pending, "has never signed in")
	assert.Equal(t, http.StatusForbidden, add("grace@example.com", "eve@example.com", "member", nil), "not an owner")
	assert.Equal(t, []string{"success", "success", "denied"}, r.outcomes(t, "team.add_member"))

	member := path + "/members/" + grace.UserID.String()
	require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodPatch, member, object{"role": "owner"}, &grace).status)
	assert.Equal(t, apigen.TeamRole("owner"), grace.Role)
	require.Equal(t, http.StatusNoContent, r.call(t, "ada@example.com", http.MethodDelete, member, nil, nil).status)
	r.refused(t, "ada@example.com", http.MethodDelete, member, nil, http.StatusNotFound)

	// Only administrators may leave a team without an owner.
	self := path + "/members/" + r.userID(t, "ada@example.com")
	last := r.refused(t, "ada@example.com", http.MethodDelete, self, nil, http.StatusConflict)
	assert.Equal(t, apigen.ErrorCodeInvalidState, last.Code)
	assert.Equal(t, http.StatusNoContent, r.call(t, administrator, http.MethodDelete, self, nil, nil).status)
}

func TestTeamsHandler_CreateAndUpdate(t *testing.T) {
	r := start(t)
	costCenter := r.create(t, "/admin/cost-centers", object{"code": "CC-1", "name": "Platform"})
	path := "/teams/" + r.create(t, "/teams", object{"slug": "payments", "name": "Payments", "defaultCostCenterId": costCenter})
	taken := r.refused(t, administrator, http.MethodPost, "/teams", object{"slug": "payments", "name": "Again"}, http.StatusConflict)
	assert.Equal(t, apigen.ErrorCodeNameTaken, taken.Code)

	var team apigen.TeamDetail
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPatch, path, object{"name": "Money"}, &team).status)
	assert.Equal(t, "Money", team.Name)
	require.NotNil(t, team.DefaultCostCenter, "absent means unchanged")
	assert.Equal(t, "CC-1", team.DefaultCostCenter.Code)
	r.call(t, administrator, http.MethodPatch, path, object{"defaultCostCenterId": nil}, &team)
	assert.Nil(t, team.DefaultCostCenter, "null removes it")
	r.call(t, administrator, http.MethodPatch, path, object{"defaultCostCenterId": costCenter, "active": false}, &team)
	assert.NotNil(t, team.DefaultCostCenter)
	assert.False(t, team.Active)

	invalid := r.refused(t, administrator, http.MethodPatch, path,
		object{"defaultCostCenterId": uuid.NewString()}, http.StatusUnprocessableEntity)
	assert.Equal(t, apigen.ErrorCodeValidationFailed, invalid.Code)
	require.NotNil(t, invalid.Fields)
	require.Len(t, *invalid.Fields, 1)
	assert.Equal(t, "defaultCostCenterId", (*invalid.Fields)[0].Field)
	assert.Equal(t, "unknown_cost_center", (*invalid.Fields)[0].Code)
}
