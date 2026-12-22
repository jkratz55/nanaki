package localprovider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/portal/gitops/gitrepo"
	"github.com/jkratz55/nanaki/internal/testutil/gittest"
)

const listURL = "http://localhost:8080/dev/pull-requests"

func newPullRequests(t *testing.T, remote *gittest.Repository) *PullRequests {
	t.Helper()
	pulls, err := NewPullRequests(t.Context(), remote.Path, "", listURL)
	require.NoError(t, err)
	return pulls
}

func mustOpen(t *testing.T, pulls *PullRequests, branch string) gitops.PullRequest {
	t.Helper()
	pull, err := pulls.Open(t.Context(), gitops.OpenRequest{Branch: branch, Title: branch, Reviewers: []string{"admin"}})
	require.NoError(t, err)
	return pull
}

// The way of a change request: a branch pushed by the Portal ends up in the target branch.
func TestPullRequests_MergeWhatTheRepoPushed(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"a": "1\n", "b": "1\n"})
	repo := gitrepo.New(gitrepo.Options{
		URL: remote.Path, WorkDir: t.TempDir(), Author: gitrepo.Author{Name: "Nanaki", Email: "nanaki@example.com"},
	}, clock.System{}, zaptest.NewLogger(t))
	pulls := newPullRequests(t, remote)
	base, err := repo.Sync(t.Context())
	require.NoError(t, err)

	// Both start from the same commit, so the second merge is not a fast-forward.
	for id, file := range []string{"a", "b"} {
		branch := "nanaki/" + file
		pushed, err := repo.PushBranch(t.Context(), gitops.PushRequest{
			Branch: branch, Base: base, Message: "change " + file, Edits: []gitops.FileEdit{{Path: file, Content: []byte("2\n")}},
		})
		require.NoError(t, err)
		opened := mustOpen(t, pulls, branch)
		assert.Equal(t, int64(id+1), opened.ID)
		assert.Equal(t, gitops.PullRequestOpen, opened.State)
		assert.Equal(t, pushed, opened.Head)
		found, err := pulls.FindOpenByBranch(t.Context(), branch)
		require.NoError(t, err)
		assert.Equal(t, &opened, found)
		mergeability, err := pulls.Mergeability(t.Context(), opened.ID)
		require.NoError(t, err)
		assert.Equal(t, gitops.Mergeability{Mergeable: true}, mergeability)

		merged, err := pulls.Merge(t.Context(), opened.ID, opened.Version, "Merge it")
		require.NoError(t, err)
		assert.Equal(t, gitops.PullRequestMerged, merged.State)
		assert.Equal(t, remote.Head("main"), merged.MergeCommit)
		assert.Equal(t, pushed, remote.Git("rev-parse", merged.MergeCommit+"^2"))
		found, err = pulls.FindOpenByBranch(t.Context(), branch)
		require.NoError(t, err)
		assert.Nil(t, found)
	}
	head, err := repo.Sync(t.Context())
	require.NoError(t, err)
	changes, err := repo.ChangedFiles(t.Context(), base, head, "")
	require.NoError(t, err)
	assert.Len(t, changes, 2)
	remote.Git("fsck", "--strict")
}

func TestPullRequests_Conflict(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"a": "1\n"})
	remote.Git("branch", "x")
	remote.Commit("x", map[string]string{"a": "x\n"})
	head := remote.Commit("main", map[string]string{"a": "main\n"})
	pulls := newPullRequests(t, remote)
	pull := mustOpen(t, pulls, "x")
	mergeability, err := pulls.Mergeability(t.Context(), pull.ID)
	require.NoError(t, err)
	assert.Equal(t, gitops.Mergeability{Conflicted: true}, mergeability)
	_, err = pulls.Merge(t.Context(), pull.ID, pull.Version, "m")
	require.ErrorIs(t, err, errConflict)
	assert.Equal(t, head, remote.Head("main"))
	pull, err = pulls.Get(t.Context(), pull.ID)
	require.NoError(t, err)
	assert.Equal(t, gitops.PullRequestOpen, pull.State)

	remote.Git("branch", "-D", "x")
	_, err = pulls.Mergeability(t.Context(), pull.ID)
	assert.Error(t, err, "a missing branch is not a conflict")
}

func TestPullRequests_Decline(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"a": "1"})
	remote.Git("branch", "x")
	pulls := newPullRequests(t, remote)
	pull := mustOpen(t, pulls, "x")
	_, err := pulls.Open(t.Context(), gitops.OpenRequest{Branch: "x"})
	require.ErrorContains(t, err, "has an open pull request")
	require.ErrorContains(t, pulls.Decline(t.Context(), pull.ID, 7, ""), "has version 0, not 7")
	_, err = pulls.Merge(t.Context(), pull.ID, 7, "")
	require.ErrorContains(t, err, "has version 0, not 7")
	require.NoError(t, pulls.Comment(t.Context(), pull.ID, "hm"))
	require.NoError(t, pulls.Decline(t.Context(), pull.ID, 0, "no"))
	assert.Equal(t, []string{"hm", "no"}, pulls.list()[0].Comments)

	for _, err := range []error{pulls.Decline(t.Context(), pull.ID, 1, ""), pulls.review(t.Context(), pull.ID, gitops.Reviewer{}, true)} {
		require.ErrorContains(t, err, "is DECLINED")
	}
	assert.Equal(t, int64(2), mustOpen(t, pulls, "x").ID, "the branch can have another one now")
}

// Otherwise somebody could add to a change after it was approved.
func TestPullRequests_NoticeAPush(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"a": "1"})
	remote.Git("branch", "x")
	pulls := newPullRequests(t, remote)
	opened := mustOpen(t, pulls, "x")
	pushed := remote.Commit("x", map[string]string{"b": "2"})
	_, err := pulls.Merge(t.Context(), opened.ID, opened.Version, "")
	require.ErrorIs(t, err, gitops.ErrOutOfDate)

	found, err := pulls.Get(t.Context(), opened.ID)
	require.NoError(t, err)
	assert.Equal(t, pushed, found.Head)
	merged, err := pulls.Merge(t.Context(), found.ID, found.Version, "")
	require.NoError(t, err)
	assert.Equal(t, pushed, merged.Head)
}

func TestPullRequests_SurviveARestart(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"a": "1"})
	remote.Git("branch", "x")
	remote.Git("branch", "y")
	pulls := newPullRequests(t, remote)
	pull := mustOpen(t, pulls, "x")
	require.NoError(t, pulls.review(t.Context(), pull.ID, gitops.Reviewer{Slug: "admin", Email: "admin@example.com"}, true))

	again := newPullRequests(t, remote)
	assert.Equal(t, pulls.list(), again.list())
	assert.Equal(t, int64(2), mustOpen(t, again, "y").ID)

	require.NoError(t, os.WriteFile(filepath.Join(remote.Path, "nanaki-pull-requests.json"), []byte("{"), 0o600))
	_, err := NewPullRequests(t.Context(), remote.Path, "", listURL)
	assert.Error(t, err)
}

func TestPullRequests_Unknown(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"a": "1"})
	pulls := newPullRequests(t, remote)
	_, err := pulls.Open(t.Context(), gitops.OpenRequest{Branch: "nosuch"})
	require.Error(t, err)
	for _, id := range []int64{-1, 0, 1} {
		_, err := pulls.Get(t.Context(), id)
		require.ErrorIs(t, err, gitops.ErrUnknownPullRequest)
		_, err = pulls.Mergeability(t.Context(), id)
		require.Error(t, err)
		require.Error(t, pulls.Comment(t.Context(), id, "x"))
	}
	_, err = NewPullRequests(t.Context(), t.TempDir(), "", listURL)
	assert.ErrorContains(t, err, "default branch")
}
