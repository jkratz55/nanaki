package gitrepo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

// A link could point to anything, such as a file of the Portal's own.
func TestClone_IgnoresSymbolicLinks(t *testing.T) {
	remote := newRemote(t)
	target := remote.Git("rev-parse", "main:README.md")
	remote.Git("update-index", "--add", "--cacheinfo", "120000,"+target+",clusters/link.yaml")
	commit := remote.Git("commit-tree", "-m", "link", "-p", remote.Head("main"), remote.Git("write-tree"))
	remote.Git("update-ref", "refs/heads/main", commit)

	repo := newRepo(t, remote.Path)
	head := mustSync(t, repo)
	_, found, err := repo.ReadFile(t.Context(), head, "clusters/link.yaml")
	require.NoError(t, err)
	assert.False(t, found)
	files, err := repo.ListFiles(t.Context(), head, "clusters")
	require.NoError(t, err)
	assert.Empty(t, files)
	_, err = repo.PushBranch(t.Context(), edit(head, "x", gitops.FileEdit{Path: "clusters/link.yaml", Content: []byte("x")}))
	assert.ErrorContains(t, err, "not a regular file")
}

// The branch may not have moved since the clone lost its objects, so that a fetch has
// nothing to do.
func TestClone_FetchReplacesAMissingHead(t *testing.T) {
	remote := newRemote(t)
	directory := t.TempDir()
	c, err := newClone(t.Context(), directory, remote.Path, "main", nil)
	require.NoError(t, err)
	_, err = c.fetch(t.Context())
	require.NoError(t, err)

	require.NoError(t, os.RemoveAll(filepath.Join(directory, "objects", "pack")))
	c.repository, err = git.PlainOpen(directory) // The old one still has the objects in memory.
	require.NoError(t, err)
	c.remote, err = c.repository.Remote(remoteName)
	require.NoError(t, err)
	head, err := c.fetch(t.Context())
	require.NoError(t, err)
	_, err = c.commit(head)
	assert.NoError(t, err)
}
