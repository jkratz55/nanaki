package bitbucketdc

import (
	"slices"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

// Statuses of a participant. Bitbucket has called NEEDS_WORK "changes requested" in some
// places since version 8, so whatever is not known counts as an objection.
const (
	statusApproved   = "APPROVED"
	statusUnapproved = "UNAPPROVED"
)

// pullRequest is a pull request as Bitbucket describes it, as far as Nanaki cares.
type pullRequest struct {
	ID      int64                   `json:"id"`
	Version int                     `json:"version"`
	State   gitops.PullRequestState `json:"state"` // The names are the same.
	FromRef struct {
		ID           string `json:"id"`
		LatestCommit string `json:"latestCommit"`
	} `json:"fromRef"`
	ToRef struct {
		ID string `json:"id"`
	} `json:"toRef"`
	Reviewers    []participant `json:"reviewers"`
	Participants []participant `json:"participants"`
	Links        struct {
		Self []struct {
			Href string `json:"href"`
		} `json:"self"`
	} `json:"links"`
	Properties struct {
		MergeCommit struct {
			ID string `json:"id"`
		} `json:"mergeCommit"`
	} `json:"properties"`
}

type participant struct {
	User struct {
		Slug         string `json:"slug"`
		EmailAddress string `json:"emailAddress"`
	} `json:"user"`
	Status string `json:"status"`
}

func (p pullRequest) convert() gitops.PullRequest {
	converted := gitops.PullRequest{
		ID: p.ID, Version: p.Version, State: p.State, Head: p.FromRef.LatestCommit, MergeCommit: p.Properties.MergeCommit.ID,
	}
	if len(p.Links.Self) > 0 {
		converted.URL = p.Links.Self[0].Href
	}
	for _, person := range slices.Concat(p.Reviewers, p.Participants) {
		reviewer := gitops.Reviewer{Slug: person.User.Slug, Email: person.User.EmailAddress}
		list := &converted.NeedsWork
		switch person.Status {
		case "", statusUnapproved:
			continue
		case statusApproved:
			list = &converted.Approvers
		}
		if !slices.Contains(*list, reviewer) {
			*list = append(*list, reviewer)
		}
	}
	return converted
}
