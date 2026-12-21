package echolog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestNew_WritesToTheSameCore(t *testing.T) {
	core, logs := observer.New(zapcore.InfoLevel)
	logger := New(zap.New(core).Named("http"))

	logger.Debug("below the level")
	logger.Warn("listener closed", "address", ":8080")

	require.Equal(t, 1, logs.Len(), "the zap core's level applies")
	entry := logs.All()[0]
	assert.Equal(t, zapcore.WarnLevel, entry.Level)
	assert.Equal(t, "http", entry.LoggerName)
	assert.Equal(t, "listener closed", entry.Message)
	assert.Equal(t, ":8080", entry.ContextMap()["address"])
}
