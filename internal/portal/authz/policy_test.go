package authz

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/portal/auth"
)

const team = "team"

var (
	member       = auth.Identity{UserID: "member", Teams: map[string]auth.TeamRole{team: auth.RoleMember}}
	owner        = auth.Identity{UserID: "owner", Teams: map[string]auth.TeamRole{team: auth.RoleOwner}}
	admin        = auth.Identity{UserID: "admin", IsAdmin: true}
	otherOwner   = auth.Identity{UserID: "other", Teams: map[string]auth.TeamRole{"another": auth.RoleOwner}}
	nobody       = auth.Identity{}
	unknownTeams = auth.Identity{UserID: "x", Teams: map[string]auth.TeamRole{"": auth.RoleOwner}}
)

// The table of SPEC §13.4, for something that belongs to a team and was requested by
// somebody else.
func TestPolicy_Authorize_Matrix(t *testing.T) {
	const yes, no = true, false
	matrix := map[Action][4]bool{ // member, owner, admin, others
		InstanceRead:              {yes, yes, yes, no},
		InstanceCreate:            {yes, yes, yes, no},
		InstanceUpdate:            {yes, yes, yes, no},
		InstanceDelete:            {yes, yes, yes, no},
		InstanceOperate:           {yes, yes, yes, no},
		InstanceRevealCredentials: {yes, yes, yes, no},
		InstanceRotateCredentials: {yes, yes, yes, no},
		InstanceAssignTeam:        {no, no, yes, no},
		ChangeRead:                {yes, yes, yes, no},
		ChangeCancel:              {no, yes, yes, no},
		ChangeApprove:             {no, no, yes, no},
		ChangeReject:              {no, no, yes, no},
		ChangeRetry:               {yes, yes, yes, no},
		TeamRead:                  {yes, yes, yes, no},
		TeamManageMembers:         {no, yes, yes, no},
		TeamManage:                {no, no, yes, no},
		CatalogRead:               {yes, yes, yes, yes},
		CatalogManage:             {no, no, yes, no},
		ClusterManage:             {no, no, yes, no},
		UserManage:                {no, no, yes, no},
		FleetManage:               {no, no, yes, no},
		AuditRead:                 {no, no, yes, no},
		"instance.unknown":        {no, no, no, no},
	}
	resource := Resource{TeamID: team, RequesterID: "somebody"}
	for action, want := range matrix {
		for i, caller := range []auth.Identity{member, owner, admin, otherOwner} {
			err := NewPolicy(false).Authorize(caller, action, resource)
			assert.Equal(t, want[i], err == nil, "%s by %s", action, caller.UserID)
			if err != nil {
				assert.ErrorIs(t, err, ErrForbidden)
			}
		}
		assert.Error(t, NewPolicy(true).Authorize(nobody, action, resource), "%s without a caller", action)
	}
}

func TestPolicy_Authorize_SomethingWithoutATeam(t *testing.T) {
	for _, caller := range []auth.Identity{member, owner, otherOwner, unknownTeams} {
		assert.Error(t, NewPolicy(false).Authorize(caller, InstanceRead, Resource{}), caller.UserID)
	}
	assert.NoError(t, NewPolicy(false).Authorize(admin, InstanceRead, Resource{}))
}

func TestPolicy_Authorize_OwnChangeRequests(t *testing.T) {
	byMember, byAdmin := Resource{TeamID: team, RequesterID: "member"}, Resource{TeamID: team, RequesterID: "admin"}
	fromGit := Resource{TeamID: team}
	formerMember := auth.Identity{UserID: "member"}
	strict, relaxed := NewPolicy(false), NewPolicy(true)

	assert.NoError(t, strict.Authorize(member, ChangeCancel, byMember))
	assert.Error(t, strict.Authorize(formerMember, ChangeCancel, byMember), "having left the team")
	for _, action := range []Action{ChangeApprove, ChangeReject} {
		assert.Error(t, strict.Authorize(admin, action, byAdmin))
		assert.NoError(t, relaxed.Authorize(admin, action, byAdmin))
		assert.NoError(t, strict.Authorize(admin, action, fromGit))
		assert.Error(t, relaxed.Authorize(member, action, byMember), "self-approval is for administrators")
	}
}
