package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/testutil/gittest"
)

func TestFleet(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"clusters/dev/a.yaml": marker, "clusters/dev-2/b.yaml": marker})
	f := fleet{repository: remote.Path, branch: "main", directory: "clusters/dev/"}
	commit, err := f.head()
	require.NoError(t, err)
	assert.Equal(t, remote.Head("main"), commit.Hash.String())
	manifests, err := f.manifests(commit)
	require.NoError(t, err)
	require.Len(t, manifests, 1)
	assert.Equal(t, "a.yaml", manifests[0].path)

	f.directory = "clusters/none"
	manifests, err = f.manifests(commit)
	require.NoError(t, err)
	assert.Empty(t, manifests)

	f.branch = "none"
	_, err = f.head()
	require.ErrorContains(t, err, "find the branch none")
	f.repository = t.TempDir()
	_, err = f.head()
	require.ErrorContains(t, err, "open ")
}

func TestDecode(t *testing.T) {
	objects, err := decode("# Managed by Nanaki.\n" + marker + "---\n# nothing\n---\n\n---\n" + marker)
	require.NoError(t, err)
	assert.Len(t, objects, 2)
	for _, content := range []string{"- a", "a: b", "apiVersion: v1\nkind: Namespace\nmetadata: {name: a}", "kind: A\nmetadata: {name: a, namespace: b}"} {
		_, err := decode(content)
		assert.Error(t, err, content)
	}
}
