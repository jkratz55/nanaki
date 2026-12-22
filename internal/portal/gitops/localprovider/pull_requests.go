package localprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

// PullRequests is a gitops.PullRequests for a bare repository. It keeps the pull requests
// in a file inside the repository. If they were gone after a restart of the Portal, its
// change requests would refer to the wrong ones, since the numbers would start again.
type PullRequests struct {
	repository repository
	target     string // branch
	url        string // of the list of pull requests
	file       string

	mutex sync.Mutex
	pulls []pullRequest // The one with ID n is at n-1.
}

var _ gitops.PullRequests = (*PullRequests)(nil)

type pullRequest struct {
	gitops.PullRequest
	Branch      string
	Title       string
	Description string
	Reviewers   []string
	Comments    []string
}

// NewPullRequests returns the pull requests of the bare repository at path into the
// target branch, or into the default branch if that is empty. The handler of Handler is
// expected at url.
func NewPullRequests(ctx context.Context, path, target, url string) (*PullRequests, error) {
	p := &PullRequests{repository: repository(path), target: target, url: url, file: filepath.Join(path, "nanaki-pull-requests.json")}
	if p.target == "" {
		var err error
		if p.target, err = p.repository.defaultBranch(ctx); err != nil {
			return nil, fmt.Errorf("find the default branch of %s: %w", path, err)
		}
	}
	data, err := os.ReadFile(p.file)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the pull requests: %w", err)
	}
	if err := json.Unmarshal(data, &p.pulls); err != nil {
		return nil, fmt.Errorf("read the pull requests in %s: %w", p.file, err)
	}
	return p, nil
}

// Open implements gitops.PullRequests.
func (p *PullRequests) Open(ctx context.Context, request gitops.OpenRequest) (gitops.PullRequest, error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	head, err := p.repository.head(ctx, request.Branch)
	if err != nil {
		return gitops.PullRequest{}, fmt.Errorf("open a pull request for %s: %w", request.Branch, err)
	}
	if p.openByBranch(request.Branch) != nil {
		return gitops.PullRequest{}, fmt.Errorf("%s has an open pull request already", request.Branch)
	}
	id := int64(len(p.pulls) + 1)
	p.pulls = append(p.pulls, pullRequest{
		PullRequest: gitops.PullRequest{ID: id, State: gitops.PullRequestOpen, Head: head, URL: fmt.Sprintf("%s/%d", p.url, id)},
		Branch:      request.Branch, Title: request.Title, Description: request.Description, Reviewers: request.Reviewers,
	})
	return p.pulls[id-1].copy(), p.save()
}

// Get implements gitops.PullRequests.
func (p *PullRequests) Get(ctx context.Context, id int64) (gitops.PullRequest, error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	pull, err := p.find(ctx, id)
	if err != nil {
		return gitops.PullRequest{}, err
	}
	return pull.copy(), nil
}

// FindOpenByBranch implements gitops.PullRequests.
func (p *PullRequests) FindOpenByBranch(ctx context.Context, branch string) (*gitops.PullRequest, error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	if pull := p.openByBranch(branch); pull != nil {
		p.refresh(ctx, pull)
		return new(pull.copy()), nil
	}
	return nil, nil //nolint:nilnil // The interface says so.
}

// Mergeability implements gitops.PullRequests.
func (p *PullRequests) Mergeability(ctx context.Context, id int64) (gitops.Mergeability, error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	pull, err := p.findOpen(ctx, id)
	if err != nil {
		return gitops.Mergeability{}, err
	}
	_, err = p.repository.tryMerge(ctx, p.target, pull.Branch)
	if err != nil && !errors.Is(err, errConflict) {
		return gitops.Mergeability{}, err
	}
	return gitops.Mergeability{Mergeable: err == nil, Conflicted: err != nil}, nil
}

// Merge implements gitops.PullRequests.
func (p *PullRequests) Merge(ctx context.Context, id int64, version int, message string) (gitops.PullRequest, error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	pull, err := p.findVersion(ctx, id, version)
	if err != nil {
		return gitops.PullRequest{}, err
	}
	commit, err := p.repository.merge(ctx, p.target, pull.Branch, message)
	if err != nil {
		return gitops.PullRequest{}, fmt.Errorf("merge pull request %d: %w", id, err)
	}
	pull.State, pull.MergeCommit = gitops.PullRequestMerged, commit
	pull.Version++
	return pull.copy(), p.save()
}

// Decline implements gitops.PullRequests.
func (p *PullRequests) Decline(ctx context.Context, id int64, version int, comment string) error {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	pull, err := p.findVersion(ctx, id, version)
	if err != nil {
		return err
	}
	pull.State = gitops.PullRequestDeclined
	pull.Version++
	if comment != "" {
		pull.Comments = append(pull.Comments, comment)
	}
	return p.save()
}

// Comment implements gitops.PullRequests.
func (p *PullRequests) Comment(ctx context.Context, id int64, text string) error {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	pull, err := p.find(ctx, id)
	if err != nil {
		return err
	}
	pull.Comments = append(pull.Comments, text)
	return p.save()
}

// review records what a reviewer thinks, which replaces what they thought before.
func (p *PullRequests) review(ctx context.Context, id int64, reviewer gitops.Reviewer, approves bool) error {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	pull, err := p.findOpen(ctx, id)
	if err != nil {
		return err
	}
	isSame := func(other gitops.Reviewer) bool { return strings.EqualFold(other.Email, reviewer.Email) }
	pull.Approvers = slices.DeleteFunc(pull.Approvers, isSame)
	pull.NeedsWork = slices.DeleteFunc(pull.NeedsWork, isSame)
	if approves {
		pull.Approvers = append(pull.Approvers, reviewer)
	} else {
		pull.NeedsWork = append(pull.NeedsWork, reviewer)
	}
	return p.save()
}

func (p *PullRequests) list() []pullRequest {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	pulls := slices.Clone(p.pulls)
	for i := range pulls {
		pulls[i].PullRequest = pulls[i].copy()
	}
	return pulls
}

func (p *PullRequests) find(ctx context.Context, id int64) (*pullRequest, error) {
	if id < 1 || id > int64(len(p.pulls)) {
		return nil, fmt.Errorf("%w: %d", gitops.ErrUnknownPullRequest, id)
	}
	pull := &p.pulls[id-1]
	p.refresh(ctx, pull)
	return pull, nil
}

// refresh notices that somebody has pushed to the branch of an open pull request.
func (p *PullRequests) refresh(ctx context.Context, pull *pullRequest) {
	if pull.State != gitops.PullRequestOpen {
		return
	}
	// Without the branch, everything stays as it was until somebody tries to merge.
	if head, err := p.repository.head(ctx, pull.Branch); err == nil && head != pull.Head {
		pull.Head = head
		pull.Version++
	}
}

func (p *PullRequests) findOpen(ctx context.Context, id int64) (*pullRequest, error) {
	pull, err := p.find(ctx, id)
	if err == nil && pull.State != gitops.PullRequestOpen {
		return nil, fmt.Errorf("pull request %d is %s", id, pull.State)
	}
	return pull, err
}

func (p *PullRequests) findVersion(ctx context.Context, id int64, version int) (*pullRequest, error) {
	pull, err := p.findOpen(ctx, id)
	if err == nil && pull.Version != version {
		return nil, fmt.Errorf("%w: pull request %d has version %d, not %d", gitops.ErrOutOfDate, id, pull.Version, version)
	}
	return pull, err
}

func (p *PullRequests) openByBranch(branch string) *pullRequest {
	index := slices.IndexFunc(p.pulls, func(pull pullRequest) bool {
		return pull.Branch == branch && pull.State == gitops.PullRequestOpen
	})
	if index < 0 {
		return nil
	}
	return &p.pulls[index]
}

func (p *PullRequests) save() error {
	data, err := json.MarshalIndent(p.pulls, "", "  ")
	if err != nil {
		return err
	}
	// Replacing the file as a whole, so that a crash cannot leave half of it.
	temporary := p.file + ".new"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return fmt.Errorf("save the pull requests: %w", err)
	}
	return os.Rename(temporary, p.file)
}

// copy returns what the interface shows, without sharing memory.
func (r pullRequest) copy() gitops.PullRequest {
	pull := r.PullRequest
	pull.Approvers, pull.NeedsWork = slices.Clone(pull.Approvers), slices.Clone(pull.NeedsWork)
	return pull
}
