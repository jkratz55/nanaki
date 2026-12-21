package instancespec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFieldError_Error(t *testing.T) {
	err := FieldError{Field: "dragonfly.shards", Code: CodeShardsOutOfRange, Message: "must be between 1 and 16"}

	require.EqualError(t, err, "dragonfly.shards: must be between 1 and 16")
}
