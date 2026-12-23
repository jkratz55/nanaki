package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/portal/operations"
)

// changeNames are what people call the types of change requests.
var changeNames = map[string]string{
	instances.TypeCreate: "Creation", instances.TypeUpdate: "Change", instances.TypeDelete: "Deletion",
}

// changeStates say how a change request stands.
var changeStates = map[gitops.Status]string{
	gitops.StatusPending:          "requested",
	gitops.StatusOpen:             "waiting to be merged",
	gitops.StatusAwaitingApproval: "waiting for approval",
	gitops.StatusMerged:           "merged and on its way to the cluster",
	gitops.StatusApplied:          "applied",
	gitops.StatusDeclined:         "declined",
	gitops.StatusCancelled:        "cancelled",
	gitops.StatusFailed:           "failed",
	gitops.StatusSuperseded:       "superseded by a later one",
}

// operationNames are what people call the kinds of operations.
var operationNames = map[engine.Operation]string{
	engine.OperationRestart: "Restart", engine.OperationFlush: "Flush", engine.OperationDiagnostic: "Diagnostic",
	engine.OperationRotateCredentials: "Password rotation",
}

// operationStates say how an operation stands.
var operationStates = map[operations.Status]string{
	operations.StatusQueued:     "requested",
	operations.StatusDispatched: "requested",
	operations.StatusRunning:    "running",
	operations.StatusSucceeded:  "succeeded",
	operations.StatusFailed:     "failed",
	operations.StatusTimedOut:   "timed out",
}

// activityView is something that happened to an instance, as clients see it.
type activityView struct {
	dbgen.ListInstanceActivityRow
}

// activityDetails are the parameters of an operation, or what the audit log says about
// something else.
type activityDetails struct {
	DB           *int            `json:"db"`
	Diagnostic   string          `json:"diagnostic"`
	Pending      bool            `json:"pending"`
	TeamID       json.RawMessage `json:"teamId"`
	CostCenterID json.RawMessage `json:"costCenterId"`
}

func (v activityView) render() (apigen.Activity, error) {
	view := apigen.Activity{Type: apigen.ActivityType(v.Type), At: v.At}
	view.Ref.ID = parseID(v.ID)
	view.Actor.Email, view.Actor.Name = v.ActorEmail, v.ActorName
	if v.IsFromGit {
		view.Actor.Name = "Git"
	}
	var details activityDetails
	if err := json.Unmarshal(v.Details, &details); err != nil {
		return view, fmt.Errorf("activity %s: %w", v.ID, err)
	}
	switch view.Type {
	case apigen.ActivityTypeChangeRequest:
		view.Summary = changeNames[v.Action] + " " + changeStates[gitops.Status(v.Status)]
	case apigen.ActivityTypeOperation:
		view.Summary = operationNames[engine.Operation(v.Action)] + details.suffix() + " " + operationStates[operations.Status(v.Status)]
	case apigen.ActivityTypeAudit:
		view.Summary = v.summarizeEntry(details)
	}
	return view, nil
}

// suffix says what exactly an operation is about.
func (d activityDetails) suffix() string {
	switch {
	case d.DB != nil:
		return fmt.Sprintf(" of database %d", *d.DB)
	case d.Diagnostic != "":
		return " " + strings.ReplaceAll(d.Diagnostic, "_", " ")
	default:
		return ""
	}
}

// summarizeEntry is for entries of the audit log.
func (v activityView) summarizeEntry(details activityDetails) string {
	if v.Action == "credentials.reveal" {
		switch {
		case audit.Outcome(v.Status) == audit.Success:
			return "Password revealed"
		case details.Pending: // Still under way, or the Portal was stopped in the middle of it.
			return "Password requested"
		default:
			return "Password requested, but not revealed"
		}
	}
	switch {
	case details.TeamID != nil && details.CostCenterID != nil:
		return "Team and cost center assigned"
	case details.CostCenterID != nil:
		return "Cost center assigned"
	default:
		return "Team assigned"
	}
}
