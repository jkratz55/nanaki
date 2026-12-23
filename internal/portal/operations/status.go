package operations

import (
	"strings"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

// Status is how far an operation has come (SPEC §6.11).
type Status string

// Statuses.
const (
	StatusQueued     Status = "queued"
	StatusDispatched Status = "dispatched" // sent to the Agent
	StatusRunning    Status = "running"    // the Agent has received it
	StatusSucceeded  Status = "succeeded"
	StatusFailed     Status = "failed"
	StatusTimedOut   Status = "timed_out"
)

// IsFinal reports whether the operation has ended.
func (s Status) IsFinal() bool {
	return s == StatusSucceeded || s == StatusFailed || s == StatusTimedOut
}

// codeInternal is for failures of which the Agent does not say more.
const codeInternal = "internal"

// statusOf returns the status and the error code for what an Agent says about the end of a
// command.
func statusOf(result *agentpb.CommandResult) (status Status, errorCode *string) {
	switch result.GetStatus() {
	case agentpb.CommandResult_STATUS_SUCCEEDED:
		return StatusSucceeded, nil
	case agentpb.CommandResult_STATUS_TIMED_OUT:
		return StatusTimedOut, nil
	default:
		code := codeInternal
		if given := result.GetErrorCode(); given != agentpb.CommandResult_ERROR_CODE_UNSPECIFIED {
			code = strings.ToLower(strings.TrimPrefix(given.String(), "ERROR_CODE_"))
		}
		return StatusFailed, &code
	}
}
