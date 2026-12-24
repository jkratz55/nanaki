package gitrepo

import (
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

func TestCheckEdits(t *testing.T) {
	assert.Error(t, checkEdits(nil))
	for _, path := range []string{"", ".", "/a", "a/", "a//b", "../a", "a/../b", "a/./b", ".git/config", "a/.GIT/b", `a\b`, "a\x00"} {
		assert.ErrorContains(t, checkEdits([]gitops.FileEdit{{Path: path}}), "not the path of a file", path)
	}
	assert.ErrorContains(t, checkEdits([]gitops.FileEdit{{Path: "a"}, {Path: "a"}}), "edited twice")
	assert.NoError(t, checkEdits([]gitops.FileEdit{{Path: "a/b.yaml"}, {Path: "a/.gitignore"}}))
}

func TestTreeEditor(t *testing.T) {
	remote := newRemote(t)
	repo := newRepo(t, remote.Path)
	head := mustSync(t, repo)
	write := func(edits ...gitops.FileEdit) (string, error) {
		commit, _, err := repo.clone.writeCommit(edit(head, "x", edits...), Author{Name: "a", Email: "a@example.com"}, repo.clock.Now())
		return commit.String(), err
	}
	content := []byte("x")

	t.Run("deletes directories that become empty", func(t *testing.T) {
		commit, err := write(gitops.FileEdit{Path: "clusters/prod-west/redis/other.yaml"})
		require.NoError(t, err)
		root, err := repo.clone.directory(commit, "clusters")
		require.NoError(t, err)
		require.Len(t, root.Entries, 1)
		assert.Equal(t, "prod", root.Entries[0].Name)
	})
	t.Run("can delete everything", func(t *testing.T) {
		files, err := repo.ListFiles(t.Context(), head, ".")
		require.NoError(t, err)
		var edits []gitops.FileEdit
		for _, file := range files {
			edits = append(edits, gitops.FileEdit{Path: file})
		}
		commit, err := write(edits...)
		require.NoError(t, err)
		files, err = repo.ListFiles(t.Context(), commit, ".")
		require.NoError(t, err)
		assert.Empty(t, files)
	})
	t.Run("sorts like Git", func(t *testing.T) {
		// As a name a comes first, but as a directory it counts as a/, which is after a-b and a.b.
		_, err := write(gitops.FileEdit{Path: "a/x", Content: content}, gitops.FileEdit{Path: "a-b", Content: content},
			gitops.FileEdit{Path: "a.b", Content: content}, gitops.FileEdit{Path: "a0", Content: content})
		require.NoError(t, err)
	})
	t.Run("writes empty files", func(t *testing.T) {
		commit, err := write(gitops.FileEdit{Path: "empty", Content: []byte{}})
		require.NoError(t, err)
		data, found, err := repo.ReadFile(t.Context(), commit, "empty")
		require.NoError(t, err)
		assert.True(t, found)
		assert.Empty(t, data)
	})
	refused := map[string][]gitops.FileEdit{
		"clusters/none.yaml does not exist":   {{Path: "clusters/none.yaml"}},
		"no/dir does not exist":               {{Path: "no/dir"}},
		"clusters/prod is not a regular file": {{Path: "clusters/prod", Content: content}},
		"README.md is not a directory":        {{Path: "README.md/x", Content: content}},
		"new is not a directory":              {{Path: "new", Content: content}, {Path: "new/x", Content: content}},
		"the edits change nothing":            {{Path: "README.md", Content: []byte("Fleet\n")}},
		"there is nothing to commit":          nil,
	}
	for want, edits := range refused {
		_, err := write(edits...)
		assert.ErrorContains(t, err, want)
	}
	assert.Equal(t, plumbing.NewHash(head).String(), remote.Head("main"))
}
