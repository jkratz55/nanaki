package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/testutil/gittest"
)

const redisFile = "clusters/prod/redis/orders.yaml"

func newRemote(t *testing.T) *gittest.Repository {
	return gittest.NewRepository(t, map[string]string{
		"README.md": "Fleet\n", redisFile: "orders: 1\n", "clusters/prod/redis/_nanaki.yaml": "marker\n",
		"clusters/prod-west/redis/other.yaml": "other\n",
	})
}

func newRepo(t *testing.T, url string) *Repo {
	return New(Options{
		URL: url, WorkDir: t.TempDir(), Author: Author{Name: "Nanaki", Email: "svc-nanaki@example.com"},
	}, clock.System{}, zaptest.NewLogger(t))
}

func mustSync(t *testing.T, repo *Repo) string {
	t.Helper()
	head, err := repo.Sync(t.Context())
	require.NoError(t, err)
	return head
}

func edit(base, branch string, edits ...gitops.FileEdit) gitops.PushRequest {
	return gitops.PushRequest{Branch: branch, Base: base, Edits: edits, Message: "nanaki: update\n\nChange-Id: 1\n"}
}

func TestRepo_ReadsCommits(t *testing.T) {
	remote := newRemote(t)
	repo := newRepo(t, remote.Path)
	first := mustSync(t, repo)
	assert.Equal(t, remote.Head("main"), first)

	remote.Commit("main", map[string]string{redisFile: "orders: 2\n", "clusters/prod/dragonfly/s.yaml": "s\n", "docs/a": "a"})
	remote.Commit("main", map[string]string{"clusters/prod/redis/_nanaki.yaml": "", "clusters/prod-west/redis/other.yaml": "x"})
	remote.Commit("elsewhere", map[string]string{"clusters/prod/redis/no.yaml": "no"})
	second := mustSync(t, repo)
	assert.Equal(t, remote.Head("main"), second)

	for commit, want := range map[string]string{first: "orders: 1\n", second: "orders: 2\n"} {
		data, found, err := repo.ReadFile(t.Context(), commit, redisFile)
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, want, string(data))
	}
	for _, absent := range []string{"clusters/prod/redis", "clusters/prod/redis/no.yaml", "no/such/file", "README.md/x"} {
		_, found, err := repo.ReadFile(t.Context(), second, absent)
		require.NoError(t, err, absent)
		assert.False(t, found, absent)
	}

	files, err := repo.ListFiles(t.Context(), second, "clusters/prod")
	require.NoError(t, err)
	assert.Equal(t, []string{"clusters/prod/dragonfly/s.yaml", redisFile}, files)
	files, err = repo.ListFiles(t.Context(), second, "")
	require.NoError(t, err)
	assert.Len(t, files, 5)
	files, err = repo.ListFiles(t.Context(), second, "no/such")
	require.NoError(t, err)
	assert.Empty(t, files)

	changes, err := repo.ChangedFiles(t.Context(), first, second, "clusters/prod")
	require.NoError(t, err)
	assert.ElementsMatch(t, []gitops.FileChange{
		{Path: redisFile}, {Path: "clusters/prod/dragonfly/s.yaml"}, {Path: "clusters/prod/redis/_nanaki.yaml", Deleted: true},
	}, changes)
	changes, err = repo.ChangedFiles(t.Context(), second, second, "clusters")
	require.NoError(t, err)
	assert.Empty(t, changes)
	changes, err = repo.ChangedFiles(t.Context(), first, second, "clusters/prod/dragonfly")
	require.NoError(t, err, "the directory is new")
	assert.Equal(t, []gitops.FileChange{{Path: "clusters/prod/dragonfly/s.yaml"}}, changes)
}

// Moving a file is how somebody would rename an instance by hand: one is gone, one is new.
func TestRepo_ChangedFiles_ReportsAMoveAsTwoChanges(t *testing.T) {
	remote := newRemote(t)
	repo := newRepo(t, remote.Path)
	before := mustSync(t, repo)
	remote.Commit("main", map[string]string{redisFile: "", "clusters/prod/redis/carts.yaml": "orders: 1\n"})
	changes, err := repo.ChangedFiles(t.Context(), before, mustSync(t, repo), "clusters")
	require.NoError(t, err)
	assert.ElementsMatch(t, []gitops.FileChange{{Path: redisFile, Deleted: true}, {Path: "clusters/prod/redis/carts.yaml"}}, changes)
}

func TestRepo_UnknownCommit(t *testing.T) {
	repo := newRepo(t, newRemote(t).Path)
	head := mustSync(t, repo)
	first := repo.clone
	defer func() { assert.Same(t, first, repo.clone, "there was no reason to make a new clone") }()
	for _, commit := range []string{"", "main", strings.Repeat("a", 40)} {
		_, _, err := repo.ReadFile(t.Context(), commit, redisFile)
		require.ErrorIs(t, err, gitops.ErrUnknownCommit)
		_, err = repo.ListFiles(t.Context(), commit, "clusters")
		require.ErrorIs(t, err, gitops.ErrUnknownCommit)
		_, err = repo.ChangedFiles(t.Context(), commit, head, "clusters")
		require.ErrorIs(t, err, gitops.ErrUnknownCommit)
		_, err = repo.ChangedFiles(t.Context(), head, commit, "clusters")
		require.ErrorIs(t, err, gitops.ErrUnknownCommit)
		_, err = repo.PushBranch(t.Context(), edit(commit, "nanaki/1", gitops.FileEdit{Path: "a", Content: []byte("a")}))
		require.ErrorIs(t, err, gitops.ErrUnknownCommit)
	}
}

func TestRepo_PushBranch(t *testing.T) {
	remote := newRemote(t)
	repo := newRepo(t, remote.Path)
	base := mustSync(t, repo)
	moved := remote.Commit("main", map[string]string{"docs/a": "a"}) // A commit in the meantime does not matter.

	commit, err := repo.PushBranch(t.Context(), edit(base, "nanaki/1",
		gitops.FileEdit{Path: redisFile, Content: []byte("orders: 2\n")},
		gitops.FileEdit{Path: "clusters/prod/dragonfly/s.yaml", Content: []byte("s\n")},
		gitops.FileEdit{Path: "clusters/prod-west/redis/other.yaml"}))
	require.NoError(t, err)
	assert.Equal(t, commit, remote.Head("nanaki/1"))
	assert.Equal(t, moved, remote.Head("main"), "the target branch must not move")
	assert.Equal(t, base, remote.Git("rev-parse", commit+"^"), "exactly one commit")
	assert.Equal(t, "Nanaki svc-nanaki@example.com Nanaki svc-nanaki@example.com", remote.Git("log", "-1", "--format=%an %ae %cn %ce", commit))
	assert.Equal(t, "nanaki: update\n\nChange-Id: 1", remote.Git("log", "-1", "--format=%B", commit))
	assert.Equal(t, "A\tclusters/prod/dragonfly/s.yaml\nD\tclusters/prod-west/redis/other.yaml\nM\t"+redisFile,
		sortLines(remote.Git("diff", "--name-status", base, commit)))
	remote.Git("fsck", "--strict", "--full")

	commits, found, err := repo.RemoteBranchHead(t.Context(), "nanaki/1")
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, commit, commits)

	_, err = repo.PushBranch(t.Context(), edit(commit, "nanaki/1", gitops.FileEdit{Path: "x", Content: []byte("x")}))
	require.ErrorContains(t, err, "exists already", "it would have become the second commit")
	assert.Equal(t, commit, remote.Head("nanaki/1"))

	for range 2 { // The second time there is nothing to delete.
		require.NoError(t, repo.DeleteRemoteBranch(t.Context(), "nanaki/1"))
		assert.Empty(t, remote.Head("nanaki/1"))
	}
	_, found, err = repo.RemoteBranchHead(t.Context(), "nanaki/1")
	require.NoError(t, err)
	assert.False(t, found)
}

// What is sent must not grow with the history or the size of the repository.
func TestRepo_PushBranch_SendsOnlyWhatIsNew(t *testing.T) {
	remote := newRemote(t)
	repo := newRepo(t, remote.Path)
	base := mustSync(t, repo)
	before := remote.Git("count-objects")
	_, err := repo.PushBranch(t.Context(), edit(base, "nanaki/1", gitops.FileEdit{Path: redisFile, Content: []byte("orders: 2\n")}))
	require.NoError(t, err)
	_, objects, err := repo.clone.writeCommit(edit(base, "x", gitops.FileEdit{Path: redisFile, Content: []byte("orders: 3\n")}), Author{}, time.Now())
	require.NoError(t, err)
	assert.Len(t, objects, 6, "the commit, the file and the four directories around it")
	assert.NotEqual(t, before, remote.Git("count-objects"))
}

func TestRepo_OnlyPullRequestsChangeTheTargetBranch(t *testing.T) {
	remote := newRemote(t)
	repo := newRepo(t, remote.Path)
	head := mustSync(t, repo)
	first := repo.clone
	for branch, want := range map[string]string{"main": "target branch", "": "not the name", "a b": "not the name", "x..y": "not the name"} {
		_, err := repo.PushBranch(t.Context(), edit(head, branch, gitops.FileEdit{Path: "a", Content: []byte("a")}))
		require.ErrorContains(t, err, want)
		require.ErrorContains(t, repo.DeleteRemoteBranch(t.Context(), branch), want)
	}
	assert.Equal(t, head, remote.Head("main"))
	assert.Same(t, first, repo.clone, "there was no reason to make a new clone")
}

func TestRepo_FollowsTheConfiguredBranch(t *testing.T) {
	remote := newRemote(t)
	want := remote.Commit("production", map[string]string{"p": "p"})
	repo := newRepo(t, remote.Path)
	repo.options.Branch = "production"
	assert.Equal(t, want, mustSync(t, repo))

	remote.Git("update-ref", "refs/heads/production", remote.Head("main"))
	assert.Equal(t, remote.Head("main"), mustSync(t, repo), "the history was rewritten")
}

func TestRepo_ExplainsAnUnusableRepository(t *testing.T) {
	remote := newRemote(t)
	repo := newRepo(t, remote.Path)
	repo.options.Branch = "nosuch"
	_, err := repo.Sync(t.Context())
	require.ErrorContains(t, err, "fetch nosuch")

	_, err = newRepo(t, filepath.Join(t.TempDir(), "nosuch")).Sync(t.Context())
	require.ErrorContains(t, err, "repository not found")

	remote.Git("symbolic-ref", "HEAD", "refs/heads/nosuch")
	_, err = newRepo(t, remote.Path).Sync(t.Context())
	require.ErrorContains(t, err, "set gitops.branch")
}

// A crash or a full disk must not stop all changes until somebody replaces the pod.
func TestRepo_SurvivesADamagedClone(t *testing.T) {
	remote := newRemote(t)
	push := func(t *testing.T, repo *Repo, branch string) {
		t.Helper()
		head := mustSync(t, repo)
		_, err := repo.PushBranch(t.Context(), edit(head, branch, gitops.FileEdit{Path: redisFile, Content: []byte(branch)}))
		require.NoError(t, err)
		assert.Equal(t, branch, remote.Git("show", branch+":"+redisFile))
	}
	t.Run("left by another process", func(t *testing.T) {
		repo := newRepo(t, remote.Path)
		left := filepath.Join(repo.options.WorkDir, "fleet.git")
		require.NoError(t, os.MkdirAll(left, 0o750))
		for _, name := range []string{"index.lock", "HEAD", "HEAD.lock", "config", "packed-refs.lock"} {
			require.NoError(t, os.WriteFile(filepath.Join(left, name), []byte("garbage"), 0o600))
		}
		push(t, repo, "left")
	})
	damages := map[string]func(directory string) error{
		"deleted":         os.RemoveAll,
		"without objects": func(directory string) error { return os.RemoveAll(filepath.Join(directory, "objects")) },
		"with lock files": func(directory string) error {
			return os.WriteFile(filepath.Join(directory, "index.lock"), nil, 0o600)
		},
		"with truncated files": func(directory string) error {
			packs, err := filepath.Glob(filepath.Join(directory, "objects", "pack", "*"))
			for _, path := range packs {
				err = errors.Join(err, os.Remove(path), os.WriteFile(path, []byte("garbage"), 0o600))
			}
			return err
		},
	}
	for name, damage := range damages {
		t.Run(name, func(t *testing.T) {
			repo := newRepo(t, remote.Path)
			mustSync(t, repo)
			require.NoError(t, damage(filepath.Join(repo.options.WorkDir, "fleet.git")))
			remote.Commit("main", map[string]string{"n": name}) // So that there is something to fetch.
			push(t, repo, strings.ReplaceAll(name, " ", "-"))
		})
	}
}

func TestRepo_LeavesOtherFilesInTheWorkDirectoryAlone(t *testing.T) {
	repo := newRepo(t, newRemote(t).Path)
	mine := filepath.Join(repo.options.WorkDir, "mine")
	require.NoError(t, os.WriteFile(mine, nil, 0o600))
	mustSync(t, repo)
	assert.FileExists(t, mine)
}

func TestRepo_RunsOneOperationAtATime(t *testing.T) {
	repo := newRepo(t, newRemote(t).Path)
	head := mustSync(t, repo)
	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			branch := fmt.Sprintf("nanaki/%d", i)
			_, err := repo.PushBranch(t.Context(), edit(head, branch, gitops.FileEdit{Path: branch, Content: []byte("x")}))
			assert.NoError(t, err)
			_, err = repo.Sync(t.Context())
			assert.NoError(t, err)
		})
	}
	group.Wait()

	repo.busy <- struct{}{}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	_, err := repo.Sync(ctx)
	assert.ErrorIs(t, err, context.DeadlineExceeded, "whoever waits must be able to give up")
}

// sortLines makes the order of "git diff --name-status" that of the statuses.
func sortLines(text string) string {
	lines := strings.Split(text, "\n")
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}
