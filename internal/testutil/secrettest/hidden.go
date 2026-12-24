package secrettest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// AssertHidden checks that no usual way of printing, encoding or logging a value shows
// the plaintext that it holds.
func AssertHidden(t *testing.T, value any, plaintext string) {
	t.Helper()
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		assert.NotContains(t, fmt.Sprintf(verb, value), plaintext, verb)
	}
	if encoded, err := json.Marshal(value); err == nil { // What cannot be encoded shows nothing.
		assert.NotContains(t, string(encoded), plaintext, "JSON")
	}

	fields := []zap.Field{
		zap.Any("any", value), zap.Reflect("reflect", value), zap.Any("nested", map[string]any{"value": value}),
	}
	if stringer, ok := value.(fmt.Stringer); ok {
		fields = append(fields, zap.Stringer("stringer", stringer))
	}
	var out bytes.Buffer
	written := zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(&out), zapcore.DebugLevel)
	observed, entries := observer.New(zapcore.DebugLevel)
	zap.New(zapcore.NewTee(written, observed)).Info("a value", fields...)
	assert.NotContains(t, out.String(), plaintext, "log")
	assert.NotContains(t, fmt.Sprintf("%+v", entries.All()[0].ContextMap()), plaintext, "fields of a log entry")
}
