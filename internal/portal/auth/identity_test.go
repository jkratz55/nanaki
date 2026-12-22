package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCallerFrom(t *testing.T) {
	_, found := CallerFrom(t.Context())
	assert.False(t, found)

	caller, found := CallerFrom(withCaller(t.Context(), Caller{CSRFToken: "x"}))
	assert.True(t, found)
	assert.Equal(t, "x", caller.CSRFToken)
}

func TestCaller_Key(t *testing.T) {
	ada := Identity{UserID: "ada"}
	keys := map[string]bool{
		Caller{Identity: ada}.Key():                     true,
		Caller{Identity: ada, session: []byte{1}}.Key(): true,
		Caller{Identity: ada, session: []byte{2}}.Key(): true,
		Caller{Identity: Identity{UserID: "eve"}}.Key(): true,
	}
	assert.Len(t, keys, 4, "every session counts for itself")
}
