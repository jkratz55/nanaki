package gitops

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

func TestApproved(t *testing.T) {
	admin, developer := Reviewer{Slug: "boss", Email: "admin@example.com"}, Reviewer{Slug: "dev", Email: "dev@example.com"}
	inPortal := dbgen.ChangeRequest{ApprovedAt: new(time.Now())}
	for name, test := range map[string]struct {
		change dbgen.ChangeRequest
		pull   PullRequest
		want   Approval
	}{
		"nobody":         {},
		"in the Portal":  {change: inPortal, want: Approval{Approved: true, Source: "portal"}},
		"administrator":  {pull: PullRequest{Approvers: []Reviewer{developer, admin}}, want: Approval{Approved: true, Source: "bitbucket", Approver: "boss"}},
		"developer":      {pull: PullRequest{Approvers: []Reviewer{developer}}, want: Approval{Reason: "approved by dev, who may not approve this change in Nanaki"}},
		"without e-mail": {pull: PullRequest{Approvers: []Reviewer{{Slug: "x"}}}, want: Approval{Reason: "approved by x, who may not approve this change in Nanaki"}},
		"objection":      {inPortal, PullRequest{Approvers: []Reviewer{admin}, NeedsWork: []Reviewer{developer}}, Approval{Reason: "changes requested by dev"}},
	} {
		got := Approved(test.change, test.pull, func(email string) bool { return email != developer.Email })
		assert.Equal(t, test.want, got, name)
	}
}
