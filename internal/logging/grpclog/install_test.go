package grpclog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc/grpclog"
)

func TestInstall_KeepsWarningsAndDropsChatter(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)

	Install(zap.New(core))

	grpclog.Info("channel connectivity changed to READY")
	grpclog.Warning("transport is closing")

	require.Equal(t, 1, logs.Len())
	entry := logs.All()[0]
	assert.Equal(t, zapcore.WarnLevel, entry.Level)
	assert.Equal(t, "grpc", entry.LoggerName)
	assert.Equal(t, "transport is closing", entry.Message)
}
