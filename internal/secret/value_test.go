package secret

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

const plaintext = "hunter2-do-not-print"

func TestValue_Reveal(t *testing.T) {
	assert.Equal(t, plaintext, New(plaintext).Reveal())
	assert.Empty(t, Value{}.Reveal(), "the zero value holds nothing")
}

func TestValue_IsEmpty(t *testing.T) {
	assert.True(t, Value{}.IsEmpty())
	assert.True(t, New("").IsEmpty())
	assert.False(t, New("x").IsEmpty())
}

func TestValue_Equal(t *testing.T) {
	assert.True(t, New("a").Equal(New("a")), "equality is by content, not by pointer")
	assert.True(t, Value{}.Equal(New("")))
	assert.False(t, New("a").Equal(New("b")))
	assert.False(t, New("a").Equal(New("ab")))
}

func TestValue_IsRedactedByFmt(t *testing.T) {
	value := New(plaintext)
	// Printing a struct that merely contains a secret is the likeliest mistake,
	// and fmt cannot call Value's methods through an unexported field.
	holder := struct {
		Exported   Value
		unexported Value
	}{Exported: value, unexported: value}

	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%t"} {
		t.Run(verb, func(t *testing.T) {
			assert.NotContains(t, fmt.Sprintf(verb, value), plaintext)
			assert.NotContains(t, fmt.Sprintf(verb, &value), plaintext)
			assert.NotContains(t, fmt.Sprintf(verb, holder), plaintext)
		})
	}
	assert.Equal(t, redacted, value.String())
	assert.Equal(t, redacted, value.GoString())
}

func TestValue_IsRedactedByEncoders(t *testing.T) {
	encoded, err := json.Marshal(map[string]any{"direct": New(plaintext)})
	require.NoError(t, err)
	assert.JSONEq(t, `{"direct":"[REDACTED]"}`, string(encoded))

	text, err := New(plaintext).MarshalText()
	require.NoError(t, err)
	assert.Equal(t, redacted, string(text))
}

func TestValue_IsRedactedByZap(t *testing.T) {
	value := New(plaintext)
	fields := []zap.Field{
		zap.Any("any", value),
		zap.Any("any_pointer", &value),
		zap.Stringer("stringer", value),
		zap.Reflect("reflect", value),
		zap.Any("nested", map[string]any{"password": value}),
	}

	t.Run("json encoder", func(t *testing.T) {
		var out bytes.Buffer
		encoder := zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig())
		logger := zap.New(zapcore.NewCore(encoder, zapcore.AddSync(&out), zapcore.DebugLevel))

		logger.Info("connecting", fields...)

		assert.Contains(t, out.String(), redacted)
		assert.NotContains(t, out.String(), plaintext)
	})

	t.Run("observer", func(t *testing.T) {
		core, logs := observer.New(zapcore.DebugLevel)

		zap.New(core).Info("connecting", fields...)

		require.Equal(t, 1, logs.Len())
		assert.NotContains(t, fmt.Sprintf("%+v", logs.All()[0].ContextMap()), plaintext)
	})
}

func TestValue_HideIn(t *testing.T) {
	password := New("hunter2")
	original := errors.New("ERR syntax error near '>hunter2'")
	assert.EqualError(t, password.HideIn(original), "ERR syntax error near '>[REDACTED]'")

	harmless := errors.New("connection refused")
	assert.Same(t, harmless, password.HideIn(harmless), "the cause stays available to errors.Is")
	assert.Same(t, harmless, Value{}.HideIn(harmless))
	assert.NoError(t, password.HideIn(nil))
}
