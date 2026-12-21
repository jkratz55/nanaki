package checks

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/analysis"
)

func TestAll_IsAValidSet(t *testing.T) {
	require.NoError(t, analysis.Validate(All()))
	assert.Len(t, All(), 5)
}
