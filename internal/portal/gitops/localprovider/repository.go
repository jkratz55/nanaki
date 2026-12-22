package localprovider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// repository is the path of a bare repository. Its methods run git, because go-git
// cannot merge.
type repository string

// errConflict says that two branches changed the same lines.
var errConflict = errors.New("the branches conflict")

func (r repository) git(ctx context.Context, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", arguments...) //nolint:gosec // No shell, and only for development.
	command.Dir = string(r)
	const name, email = "Local Git host", "git-host@example.com"
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME="+name, "GIT_AUTHOR_EMAIL="+email,
		"GIT_COMMITTER_NAME="+name, "GIT_COMMITTER_EMAIL="+email)
	var output, complaint bytes.Buffer
	command.Stdout, command.Stderr = &output, &complaint
	if err := command.Run(); err != nil {
		return strings.TrimSpace(output.String()), fmt.Errorf("git %s: %w: %s", arguments[0], err, strings.TrimSpace(complaint.String()))
	}
	return strings.TrimSpace(output.String()), nil
}

func (r repository) defaultBranch(ctx context.Context) (string, error) {
	return r.git(ctx, "symbolic-ref", "--short", "HEAD")
}

func (r repository) head(ctx context.Context, branch string) (string, error) {
	return r.git(ctx, "rev-parse", "--verify", "refs/heads/"+branch)
}

// merged is the result of merging two branches that has not been committed yet.
type merged struct {
	target, source string // commits
	tree           string
}

// tryMerge changes nothing, and fails with errConflict if the branches conflict.
func (r repository) tryMerge(ctx context.Context, target, source string) (merged, error) {
	var result merged
	var err error
	if result.target, err = r.head(ctx, target); err != nil {
		return merged{}, err
	}
	if result.source, err = r.head(ctx, source); err != nil {
		return merged{}, err
	}
	result.tree, err = r.git(ctx, "merge-tree", "--write-tree", "--no-messages", result.target, result.source)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 { // As the commits exist, it means nothing else.
		return merged{}, errConflict
	}
	return result, err
}

// merge adds a merge commit to the target branch and returns it.
func (r repository) merge(ctx context.Context, target, source, message string) (string, error) {
	result, err := r.tryMerge(ctx, target, source)
	if err != nil {
		return "", err
	}
	commit, err := r.git(ctx, "commit-tree", result.tree, "-p", result.target, "-p", result.source, "-m", message)
	if err != nil {
		return "", err
	}
	// Fails if somebody has pushed to the branch in the meantime.
	_, err = r.git(ctx, "update-ref", "refs/heads/"+target, commit, result.target)
	return commit, err
}
