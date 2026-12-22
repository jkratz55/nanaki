package bitbucketdc

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

func TestPullRequest_Convert_Reviews(t *testing.T) {
	person := func(slug, status string) participant {
		var p participant
		p.User.Slug, p.Status = slug, status
		return p
	}
	pull := pullRequest{
		Reviewers:    []participant{person("ada", "APPROVED"), person("grace", "CHANGES_REQUESTED"), person("ken", "")},
		Participants: []participant{person("ada", "APPROVED"), person("dennis", "UNAPPROVED")},
	}.convert()
	assert.Equal(t, []gitops.Reviewer{{Slug: "ada"}}, pull.Approvers, "once, though it is in both lists")
	assert.Equal(t, []gitops.Reviewer{{Slug: "grace"}}, pull.NeedsWork, "an unknown status is an objection")
	assert.Empty(t, pull.URL)
}
