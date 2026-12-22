package instances

import (
	"github.com/jkratz55/nanaki/internal/agentpb"
)

// Status is how an instance is doing, for people.
type Status string

// All statuses. An instance that is deleted or rejected is history: another one may have
// its name.
const (
	StatusRequested    Status = "requested"
	StatusProvisioning Status = "provisioning"
	StatusReady        Status = "ready"
	StatusUpdating     Status = "updating"
	StatusDegraded     Status = "degraded"
	StatusFailed       Status = "failed"
	StatusDeleting     Status = "deleting"
	StatusDeleted      Status = "deleted"
	StatusMissing      Status = "missing"
	StatusRejected     Status = "rejected"
)

// IsLive reports whether there is such an instance, or is going to be.
func (s Status) IsLive() bool {
	return s != StatusDeleted && s != StatusRejected
}

// AllowsChanges reports whether a managed instance may be updated or deleted (SPEC §14.4).
func (s Status) AllowsChanges() bool {
	return s == StatusMissing || s.AllowsOperations()
}

// AllowsOperations reports whether there is something to restart, to look into or to
// connect to.
func (s Status) AllowsOperations() bool {
	switch s {
	case StatusProvisioning, StatusReady, StatusUpdating, StatusDegraded, StatusFailed:
		return true
	default:
		return false
	}
}

// State is what the status of an instance depends on.
type State struct {
	Deleted bool // recorded as gone for good
	Managed bool
	// EverObserved is whether an Agent has ever reported it.
	EverObserved bool
	// CreateRequest is the status of the change request that creates the instance, or "".
	CreateRequest string
	// DeleteMerged is whether a change request that deletes it was merged.
	DeleteMerged bool
	// Observed is what the Agent has last reported, or nil if there is nothing in the
	// cluster.
	Observed *agentpb.Instance
}

// DeriveStatus implements the table of SPEC §6.9.
func DeriveStatus(state State) Status {
	if state.Deleted {
		return StatusDeleted
	}
	if state.Managed && !state.EverObserved {
		switch state.CreateRequest {
		case "declined", "cancelled", "failed":
			return StatusRejected
		case "pending", "pr_open", "awaiting_approval":
			return StatusRequested
		}
	}
	phase := state.Observed.GetPhase()
	switch {
	case state.DeleteMerged, phase == agentpb.Phase_PHASE_TERMINATING:
		return StatusDeleting
	case state.Managed && !state.EverObserved:
		return StatusProvisioning
	case state.Observed == nil:
		return StatusMissing
	}
	switch phase {
	case agentpb.Phase_PHASE_PENDING, agentpb.Phase_PHASE_PROVISIONING:
		return StatusProvisioning
	case agentpb.Phase_PHASE_UPDATING:
		return StatusUpdating
	case agentpb.Phase_PHASE_FAILED:
		return StatusFailed
	case agentpb.Phase_PHASE_READY:
		return StatusReady
	default: // Also what a newer Agent may report.
		return StatusDegraded
	}
}
