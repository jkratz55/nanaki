package redislog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestBridge_LogsAtDebugUnderItsOwnName(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	bridge{logger: zap.New(core).Named("redis")}.Printf(t.Context(), "redis: connection pool: %s", "failed to dial")

	require.Equal(t, 1, logs.Len())
	entry := logs.All()[0]
	assert.Equal(t, zapcore.DebugLevel, entry.Level)
	assert.Equal(t, "redis", entry.LoggerName)
	assert.Equal(t, "redis: connection pool: failed to dial", entry.Message)
}
