package localprovider

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/testutil/gittest"
)

func TestRepository_ExplainsFailures(t *testing.T) {
	remote := gittest.NewRepository(t, map[string]string{"a": "1"})
	r := repository(remote.Path)
	branch, err := r.defaultBranch(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "main", branch)
	_, err = r.git(t.Context(), "nonsense")
	assert.ErrorContains(t, err, "is not a git command")
	_, err = r.merge(t.Context(), "main", "nosuch", "m")
	assert.ErrorContains(t, err, "git rev-parse")
	_, err = r.merge(t.Context(), "nosuch", "main", "m")
	assert.ErrorContains(t, err, "git rev-parse")
}
