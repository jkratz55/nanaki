package naming

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewReplicaID(t *testing.T) {
	first, second := NewReplicaID("nanaki-portal-0"), NewReplicaID("nanaki-portal-0")

	assert.Regexp(t, `^nanaki-portal-0-[0-9a-f]{8}$`, first)
	assert.NotEqual(t, first, second)
}
