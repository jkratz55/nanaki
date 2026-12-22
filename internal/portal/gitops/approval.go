package gitops

import (
	"strings"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// The sources of an approval.
const (
	approvedInPortal    = "portal"
	approvedInBitbucket = "bitbucket"
)

// Approval is the answer to whether a change request is approved.
type Approval struct {
	Approved bool
	Source   string // where; empty if it is not approved
	Approver string // slug of the reviewer if it was approved on the Git host
	Reason   string // why it is not approved although somebody has decided something
}

// Approved decides whether a change request is approved (SPEC §13.6.6). mayApprove tells
// for an e-mail address from the Git host whether it belongs to somebody who may approve
// this change request in the Portal: approving there must not be easier than here.
func Approved(change dbgen.ChangeRequest, pull PullRequest, mayApprove func(email string) bool) Approval {
	if len(pull.NeedsWork) > 0 {
		return Approval{Reason: "changes requested by " + slugs(pull.NeedsWork)}
	}
	if change.ApprovedAt != nil {
		return Approval{Approved: true, Source: approvedInPortal}
	}
	for _, approver := range pull.Approvers {
		if approver.Email != "" && mayApprove(approver.Email) {
			return Approval{Approved: true, Source: approvedInBitbucket, Approver: approver.Slug}
		}
	}
	if len(pull.Approvers) > 0 {
		return Approval{Reason: "approved by " + slugs(pull.Approvers) + ", who may not approve this change in Nanaki"}
	}
	return Approval{}
}

func slugs(reviewers []Reviewer) string {
	names := make([]string, len(reviewers))
	for i, reviewer := range reviewers {
		names[i] = reviewer.Slug
	}
	return strings.Join(names, ", ")
}
