package gitrepo

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

const (
	// The first fetch gets the whole history.
	cloneTimeout     = 10 * time.Minute
	operationTimeout = time.Minute
)

// Options describe a repository and how to access it.
type Options struct {
	URL     string // or the path of a repository on this machine, which needs the program git
	Branch  string // the target branch; empty means the default branch
	WorkDir string // for the clone, which goes into a directory of its own inside
	Author  Author // of commits
	Auth    transport.AuthMethod
}

// Author is the author and committer of commits.
type Author struct {
	Name  string
	Email string
}

// Repo is a gitops.Repo with a clone on disk. One operation runs at a time.
type Repo struct {
	options Options
	clock   clock.Clock
	logger  *zap.Logger
	busy    chan struct{} // A mutex that a context can stop waiting for.

	clone *clone // nil until the first operation, and after damage
}

var _ gitops.Repo = (*Repo)(nil)

// New returns a Repo. It clones when it is first used, and does not reuse a clone that a
// previous process left behind, since that may have crashed while writing it.
func New(options Options, clock clock.Clock, logger *zap.Logger) *Repo {
	return &Repo{options: options, clock: clock, logger: logger.Named("gitops.repo"), busy: make(chan struct{}, 1)}
}

// Sync implements gitops.Repo.
func (r *Repo) Sync(ctx context.Context) (head string, err error) {
	err = r.do(ctx, func(ctx context.Context, c *clone) error {
		head, err = c.fetch(ctx)
		return err
	})
	return head, err
}

// ReadFile implements gitops.Repo. Symbolic links count as absent.
func (r *Repo) ReadFile(ctx context.Context, commit, path string) (data []byte, found bool, err error) {
	err = r.do(ctx, func(_ context.Context, c *clone) error {
		data, found, err = c.readFile(commit, path)
		return err
	})
	return data, found, err
}

// ListFiles implements gitops.Repo.
func (r *Repo) ListFiles(ctx context.Context, commit, dir string) (paths []string, err error) {
	err = r.do(ctx, func(_ context.Context, c *clone) error {
		paths, err = c.listFiles(commit, dir)
		return err
	})
	return paths, err
}

// ChangedFiles implements gitops.Repo.
func (r *Repo) ChangedFiles(ctx context.Context, from, to, dir string) (changes []gitops.FileChange, err error) {
	err = r.do(ctx, func(ctx context.Context, c *clone) error {
		changes, err = c.changedFiles(ctx, from, to, dir)
		return err
	})
	return changes, err
}

// PushBranch implements gitops.Repo.
func (r *Repo) PushBranch(ctx context.Context, request gitops.PushRequest) (commit string, err error) {
	err = r.do(ctx, func(ctx context.Context, c *clone) error {
		written, objects, err := c.writeCommit(request, r.options.Author, r.clock.Now())
		if err != nil {
			return fmt.Errorf("commit to %s: %w", request.Branch, err)
		}
		commit = written.String()
		return c.pushCommit(ctx, written, objects, request.Branch)
	})
	if err != nil {
		return "", err
	}
	return commit, nil
}

// RemoteBranchHead implements gitops.Repo.
func (r *Repo) RemoteBranchHead(ctx context.Context, branch string) (commit string, found bool, err error) {
	err = r.do(ctx, func(ctx context.Context, c *clone) error {
		reference, exists, err := c.remoteReference(ctx, plumbing.NewBranchReferenceName(branch))
		if err != nil || !exists {
			return err
		}
		commit, found = reference.Hash().String(), true
		return nil
	})
	return commit, found, err
}

// DeleteRemoteBranch implements gitops.Repo.
func (r *Repo) DeleteRemoteBranch(ctx context.Context, branch string) error {
	return r.do(ctx, func(ctx context.Context, c *clone) error { return c.deleteBranch(ctx, branch) })
}

// do runs an operation when no other is running. If the clone turns out to be damaged,
// it makes a new one and tries once more.
func (r *Repo) do(ctx context.Context, operation func(ctx context.Context, c *clone) error) error {
	select {
	case r.busy <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-r.busy }()

	err := r.attempt(ctx, operation)
	if r.clone == nil || !isDamage(err) { // Without a clone, making one has just failed.
		return err
	}
	r.logger.Warn("the clone of the fleet repository is damaged; making a new one", zap.Error(err))
	r.clone = nil
	return r.attempt(ctx, operation)
}

func (r *Repo) attempt(ctx context.Context, operation func(ctx context.Context, c *clone) error) error {
	if r.clone == nil {
		if err := r.makeClone(ctx); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	return operation(ctx, r.clone)
}

func (r *Repo) makeClone(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	// Not WorkDir itself: that can be a mount point, or by mistake somebody's home directory.
	directory := filepath.Join(r.options.WorkDir, "fleet.git")
	created, err := newClone(ctx, directory, r.options.URL, r.options.Branch, r.options.Auth)
	if err != nil {
		return err
	}
	started := r.clock.Now()
	head, err := created.fetch(ctx)
	if err != nil {
		return err
	}
	r.clone = created
	r.logger.Info("cloned the fleet repository", zap.String("branch", created.branch.Short()), zap.String("commit", head),
		zap.Duration("duration_seconds", r.clock.Now().Sub(started)))
	return nil
}
