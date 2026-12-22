package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/controller/apply"
)

func TestUnion(t *testing.T) {
	a := entry{Namespace: "x", Reference: apply.Reference{Kind: "A", Name: "a"}}
	b := entry{Namespace: "x", Reference: apply.Reference{Kind: "A", Name: "b"}}
	other := entry{Namespace: "y", Reference: apply.Reference{Kind: "A", Name: "a"}}
	assert.Equal(t, []entry{a, b, other}, union([]entry{other, b}, []entry{a, b}))
	assert.Empty(t, union(nil, nil))
}
