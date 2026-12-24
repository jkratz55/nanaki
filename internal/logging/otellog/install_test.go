package otellog

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestInstall(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	Install(zap.New(core))
	otel.Handle(errors.New("no collector"))
	require.Equal(t, 1, logs.Len())
	assert.Equal(t, zapcore.WarnLevel, logs.All()[0].Level)
	assert.Equal(t, "no collector", logs.All()[0].ContextMap()["error"])
}
