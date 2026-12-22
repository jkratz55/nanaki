package gitops

// Status is where a change request is in its life (SPEC §10.1).
type Status string

// The statuses of a change request.
const (
	StatusPending          Status = "pending"
	StatusOpen             Status = "pr_open"
	StatusAwaitingApproval Status = "awaiting_approval"
	StatusMerged           Status = "merged"
	StatusApplied          Status = "applied"
	StatusDeclined         Status = "declined"
	StatusCancelled        Status = "cancelled"
	StatusFailed           Status = "failed"
	StatusSuperseded       Status = "superseded"
)

// inProgress are the statuses that change requests do not stay in.
var inProgress = []Status{StatusPending, StatusOpen, StatusAwaitingApproval, StatusMerged}

// isClosed reports whether nothing will happen to the change request any more.
func (s Status) isClosed() bool {
	switch s {
	case StatusPending, StatusOpen, StatusAwaitingApproval, StatusMerged:
		return false
	default:
		return true
	}
}
