package gittest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRepository(t *testing.T) {
	r := NewRepository(t, map[string]string{"a": "1", "b/c": "2"})
	first := r.Head("main")
	second := r.Commit("main", map[string]string{"a": "", "b/d": "3"})
	assert.Equal(t, first, r.Git("rev-parse", second+"^"))
	assert.Equal(t, second, r.Head("main"))
	assert.Equal(t, "b/c\nb/d", r.Git("ls-tree", "-r", "--name-only", "main"))
	assert.Equal(t, "3", r.Git("show", "main:b/d"))
	assert.Empty(t, r.Head("other"))
}
