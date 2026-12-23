package authz

import (
	"errors"

	"github.com/jkratz55/nanaki/internal/portal/auth"
)

// ErrForbidden means that the caller may not do what they asked for.
var ErrForbidden = errors.New("not allowed")

// Action is something that a caller wants to do.
type Action string

// Actions. The audit log contains them too.
const (
	InstanceRead              Action = "instance.read"
	InstanceCreate            Action = "instance.create"
	InstanceUpdate            Action = "instance.update"
	InstanceDelete            Action = "instance.delete"
	InstanceOperate           Action = "instance.operate" // restart, flush, diagnostics
	InstanceRevealCredentials Action = "instance.reveal_credentials"
	InstanceRotateCredentials Action = "instance.rotate_credentials"
	InstanceAssignTeam        Action = "instance.assign_team"

	ChangeRead    Action = "change.read"
	ChangeCancel  Action = "change.cancel"
	ChangeApprove Action = "change.approve"
	ChangeReject  Action = "change.reject"
	ChangeRetry   Action = "change.retry"

	TeamRead          Action = "team.read"
	TeamManageMembers Action = "team.manage_members"
	TeamManage        Action = "team.manage" // create, rename, deactivate

	CatalogRead   Action = "catalog.read"
	CatalogManage Action = "catalog.manage"
	ClusterManage Action = "cluster.manage"
	FleetManage   Action = "fleet.manage" // the fleet repository
	UserManage    Action = "user.manage"
	AuditRead     Action = "audit.read"
)

// Resource is what an action is about. The zero Resource is right for actions that are
// not about something that belongs to a team.
type Resource struct {
	TeamID      string // the team that owns the instance, or the team itself; empty if none
	RequesterID string // who made the change request; empty if it came from Git
}

// Policy decides.
type Policy struct {
	allowSelfApproval bool
}

// NewPolicy returns a Policy. With allowSelfApproval, administrators may decide about
// their own change requests.
func NewPolicy(allowSelfApproval bool) Policy {
	return Policy{allowSelfApproval: allowSelfApproval}
}

// Authorize returns nil if the caller may perform action on resource, and ErrForbidden
// otherwise. What it does not know is forbidden.
func (p Policy) Authorize(caller auth.Identity, action Action, resource Resource) error {
	if caller.UserID != "" && p.allows(caller, action, resource) {
		return nil
	}
	return ErrForbidden
}

func (p Policy) allows(caller auth.Identity, action Action, resource Resource) bool {
	role, isMember := auth.TeamRole(""), false
	if resource.TeamID != "" { // Something without a team belongs to administrators.
		role, isMember = caller.Teams[resource.TeamID]
	}
	isOwner := role == auth.RoleOwner
	isRequester := resource.RequesterID == caller.UserID

	switch action {
	case InstanceRead, InstanceCreate, InstanceUpdate, InstanceDelete, InstanceOperate, InstanceRevealCredentials,
		InstanceRotateCredentials, ChangeRead, ChangeRetry, TeamRead:
		return isMember || caller.IsAdmin
	case ChangeCancel:
		return (isMember && isRequester) || isOwner || caller.IsAdmin
	case ChangeApprove, ChangeReject:
		return caller.IsAdmin && (!isRequester || p.allowSelfApproval)
	case TeamManageMembers:
		return isOwner || caller.IsAdmin
	case InstanceAssignTeam, TeamManage, CatalogManage, ClusterManage, FleetManage, UserManage, AuditRead:
		return caller.IsAdmin
	case CatalogRead:
		return true
	default:
		return false
	}
}
