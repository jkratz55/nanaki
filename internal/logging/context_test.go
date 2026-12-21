package logging

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

func TestFromContext_PrefersTheScopedLogger(t *testing.T) {
	scoped, fallback := zap.NewExample(), zap.NewExample()

	assert.Same(t, scoped, FromContext(WithContext(context.Background(), scoped), fallback))
}

func TestFromContext_UsesTheFallback(t *testing.T) {
	fallback := zap.NewExample()

	assert.Same(t, fallback, FromContext(context.Background(), fallback))
	assert.Same(t, fallback, FromContext(WithContext(context.Background(), nil), fallback),
		"a nil logger in the context must not be returned")
}
