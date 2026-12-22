package gitops

import (
	"context"
	"errors"
)

// Errors that implementations of PullRequests return.
var (
	// ErrUnknownPullRequest means that there is none with this ID, or no longer.
	ErrUnknownPullRequest = errors.New("there is no such pull request")
	// ErrOutOfDate means that a pull request is not in the version that the caller knows.
	ErrOutOfDate = errors.New("the pull request has changed in the meantime")
)

// PullRequests is the pull request API of a Git host.
type PullRequests interface {
	// Open opens a pull request into the target branch.
	Open(ctx context.Context, request OpenRequest) (PullRequest, error)
	Get(ctx context.Context, id int64) (PullRequest, error)
	// FindOpenByBranch returns nil if the branch has no open pull request.
	FindOpenByBranch(ctx context.Context, branch string) (*PullRequest, error)
	Mergeability(ctx context.Context, id int64) (Mergeability, error)
	// Merge fails with ErrOutOfDate if the pull request has changed since the caller looked
	// at it. The caller then has to look again: there may be an objection now, or other
	// commits.
	Merge(ctx context.Context, id int64, version int, message string) (PullRequest, error)
	Decline(ctx context.Context, id int64, version int, comment string) error
	Comment(ctx context.Context, id int64, text string) error
}

// OpenRequest describes a pull request to open.
type OpenRequest struct {
	Branch      string
	Title       string
	Description string   // Markdown
	Reviewers   []string // names with which they sign in to the host
}

// PullRequestState is where a pull request is in its life.
type PullRequestState string

// The states of a pull request.
const (
	PullRequestOpen     PullRequestState = "OPEN"
	PullRequestMerged   PullRequestState = "MERGED"
	PullRequestDeclined PullRequestState = "DECLINED"
)

// PullRequest is a pull request on the Git host.
type PullRequest struct {
	ID          int64
	Version     int // for optimistic locking
	State       PullRequestState
	URL         string
	Head        string     // commit of the source branch, to which anybody may have pushed
	MergeCommit string     // empty unless merged, or if the host does not say
	Approvers   []Reviewer // reviewers and participants who approved
	NeedsWork   []Reviewer // reviewers and participants who asked for changes
}

// Reviewer is a person on the Git host. The e-mail address decides whether their
// approval counts (SPEC §13.6.6).
type Reviewer struct {
	Slug  string
	Email string
}

// Mergeability says whether a pull request can be merged, and if not, why.
type Mergeability struct {
	Mergeable  bool
	Conflicted bool
	Vetoes     []string // what the checks of the host object to, for people
}
