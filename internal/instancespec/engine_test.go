package instancespec

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEngine_IsValid(t *testing.T) {
	assert.True(t, EngineRedis.IsValid())
	assert.True(t, EngineDragonfly.IsValid())
	assert.False(t, Engine("").IsValid())
	assert.False(t, Engine("Redis").IsValid())
}
