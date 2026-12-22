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
