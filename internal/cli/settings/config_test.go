package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestConfig_ContextOf(t *testing.T) {
	config := Config{CurrentContext: "b", Contexts: []Context{{"a", "https://one"}, {"b", "https://one"}, {"c", "https://two"}}}
	context, found := config.ContextOf("https://one")
	assert.True(t, found)
	assert.Equal(t, "b", context.Name, "the current one is the best guess")
	context, _ = config.ContextOf("https://two")
	assert.Equal(t, "c", context.Name)
	_, found = config.ContextOf("https://three")
	assert.False(t, found)
}

func TestConfig_With(t *testing.T) {
	config := Config{CurrentContext: "a", Contexts: []Context{{"a", "https://one"}, {"b", "https://two"}}}
	assert.Equal(t, Config{CurrentContext: "a", Contexts: []Context{{"b", "https://two"}, {"a", "https://three"}}},
		config.With(Context{"a", "https://three"}))
	assert.Equal(t, "https://one", config.Contexts[0].Server, "the original stays as it is")
}
