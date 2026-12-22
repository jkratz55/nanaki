package gitops

import (
	"context"
	"errors"
)

// BranchPrefix is what the names of the branches of change requests start with
// (SPEC §10.3).
const BranchPrefix = "nanaki/"

// ErrUnknownCommit is returned for a commit that is not in the repository, or no longer:
// somebody may have rewritten the history of the branch.
var ErrUnknownCommit = errors.New("the commit is not in the fleet repository")

// Repo reads from and pushes to the fleet repository with the Git protocol, whatever
// the host. Paths are relative to the root of the repository and use slashes.
type Repo interface {
	// Sync fetches the target branch and returns its head commit.
	Sync(ctx context.Context) (head string, err error)
	ReadFile(ctx context.Context, commit, path string) (data []byte, found bool, err error)
	// ListFiles returns the paths of all files below dir, sorted.
	ListFiles(ctx context.Context, commit, dir string) ([]string, error)
	// ChangedFiles returns the files below dir that differ between two commits.
	ChangedFiles(ctx context.Context, from, to, dir string) ([]FileChange, error)
	// PushBranch creates a branch at a base commit plus exactly one commit, and returns
	// that commit. It fails if the branch exists.
	PushBranch(ctx context.Context, request PushRequest) (commit string, err error)
	RemoteBranchHead(ctx context.Context, branch string) (commit string, found bool, err error)
	// DeleteRemoteBranch succeeds if there is no such branch.
	DeleteRemoteBranch(ctx context.Context, branch string) error
}

// PushRequest describes a branch with one commit.
type PushRequest struct {
	Branch  string
	Base    string // commit the branch starts from
	Edits   []FileEdit
	Message string
}

// FileEdit creates, replaces or deletes a file.
type FileEdit struct {
	Path    string
	Content []byte // nil deletes the file
}

// FileChange is a file that differs between two commits.
type FileChange struct {
	Path    string
	Deleted bool // it is not in the later commit
}
