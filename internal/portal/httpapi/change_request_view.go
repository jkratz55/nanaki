package httpapi

import (
	"encoding/json"
	"time"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// changeRequestView is a change request as clients see it.
type changeRequestView struct {
	dbgen.GetChangeRequestRow
}

// resource returns what decides who may do something with the change request.
func (v changeRequestView) resource() authz.Resource {
	resource := resourceOf(v.Instance)
	resource.RequesterID = orZero(v.ChangeRequest.RequestedBy)
	return resource
}

// render returns the change request for a caller. isDelayed says whether it should have
// arrived in the cluster by now.
func (v changeRequestView) render(policy authz.Policy, caller auth.Caller, isDelayed func(mergedAt time.Time) bool) (apigen.ChangeRequest, error) {
	row := v.ChangeRequest
	view := apigen.ChangeRequest{
		ID: parseID(row.ID), Type: apigen.ChangeRequestType(row.Type), Source: apigen.ChangeRequestSource(row.Source),
		MergePolicy: apigen.MergePolicy(row.MergePolicy), Status: apigen.ChangeRequestStatus(row.Status), Reason: row.Reason,
		MergeBlockedReason: row.MergeBlockedReason, Error: row.Error, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		MergedAt: row.MergedAt, AppliedAt: row.AppliedAt, Diff: v.diff(), Approval: v.approval(),
		Consequences: convert(instances.ConsequencesOf(row), newConsequence),
	}
	view.Instance.ID, view.Instance.Name = parseID(v.Instance.ID), v.Instance.Name
	view.Instance.Engine = apigen.Engine(v.Instance.Engine)
	view.ApplyDelayed = gitops.Status(row.Status) == gitops.StatusMerged && row.MergedAt != nil && isDelayed(*row.MergedAt)
	if row.RequestedAction != nil {
		view.PendingAction = new(apigen.ChangeRequestPendingAction(*row.RequestedAction))
	}
	if row.RequestedBy != nil {
		view.RequestedBy = &apigen.UserRef{ID: parseID(*row.RequestedBy), Email: orZero(v.RequesterEmail), Name: orZero(v.RequesterName)}
	}
	if row.PRID != nil {
		view.PullRequest = &apigen.PullRequestRef{ID: *row.PRID, URL: orZero(row.PRURL)}
	}
	v.permit(&view, func(action authz.Action) bool { return policy.Authorize(caller.Identity, action, v.resource()) == nil })
	var err error
	if view.SpecBefore, err = newInstanceSpec(row.SpecBefore); err != nil {
		return view, err
	}
	view.SpecAfter, err = newInstanceSpec(row.SpecAfter)
	return view, err
}

// permit says what the caller may do now.
func (v changeRequestView) permit(view *apigen.ChangeRequest, isAllowed func(authz.Action) bool) {
	status, isUndecided := gitops.Status(v.ChangeRequest.Status), v.ChangeRequest.RequestedAction == nil
	isAwaiting := status == gitops.StatusAwaitingApproval && isUndecided
	isOpen := isAwaiting || isUndecided && (status == gitops.StatusPending || status == gitops.StatusOpen)
	view.Permissions.Approve = isAwaiting && v.ChangeRequest.ApprovedAt == nil && isAllowed(authz.ChangeApprove)
	view.Permissions.Reject = isAwaiting && isAllowed(authz.ChangeReject)
	view.Permissions.Cancel = isOpen && isAllowed(authz.ChangeCancel)
	view.Permissions.Retry = status == gitops.StatusFailed && isAllowed(authz.ChangeRetry)
}

// diff is empty for a deletion, which changes no fields.
func (v changeRequestView) diff() []apigen.ChangedField {
	if v.ChangeRequest.SpecAfter == nil {
		return []apigen.ChangedField{}
	}
	return convert(instances.Compare(v.ChangeRequest.SpecBefore, v.ChangeRequest.SpecAfter), func(d instances.Difference) apigen.ChangedField {
		return apigen.ChangedField{Field: d.Field, From: d.From, To: d.To}
	})
}

// approval returns nil if nobody has approved. When somebody approved on the Git host is
// not known, but the merge follows immediately.
func (v changeRequestView) approval() *apigen.ChangeRequestApproval {
	row := v.ChangeRequest
	switch {
	case row.ApprovedAt != nil:
		return &apigen.ChangeRequestApproval{Source: apigen.ChangeRequestApprovalSourcePortal, By: orZero(v.ApproverEmail), At: *row.ApprovedAt}
	case row.ApprovalSource != nil && row.MergedAt != nil:
		return &apigen.ChangeRequestApproval{
			Source: apigen.ChangeRequestApprovalSourceBitbucket, By: orZero(row.BitbucketApprover), At: *row.MergedAt,
		}
	default:
		return nil
	}
}

// newInstanceSpec converts a spec, which may be missing. The generated type describes the
// same document.
func newInstanceSpec(spec *instancespec.InstanceSpec) (*apigen.InstanceSpec, error) {
	if spec == nil {
		return nil, nil //nolint:nilnil // Documented above.
	}
	document, err := instancespec.CanonicalJSON(*spec)
	if err != nil {
		return nil, err
	}
	view := &apigen.InstanceSpec{}
	return view, json.Unmarshal(document, view)
}
