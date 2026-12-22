package redisconn

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRedactCommand(t *testing.T) {
	for command, want := range map[string]string{ //nolint:gosec // Invented passwords are the point of the test.
		"GET key":                              "GET key",
		"AUTH hunter2":                         "AUTH [REDACTED]",
		"auth user hunter2":                    "auth [REDACTED] [REDACTED]",
		"HELLO 3 AUTH default hunter2":         "HELLO [REDACTED] [REDACTED] [REDACTED] [REDACTED]",
		"ACL SETUSER default >hunter2":         "ACL SETUSER [REDACTED] [REDACTED]",
		"MIGRATE host 1 key AUTH hunter2":      "MIGRATE [REDACTED] [REDACTED] [REDACTED] [REDACTED] [REDACTED]",
		"CONFIG SET requirepass hunter2":       "CONFIG SET [REDACTED] [REDACTED]",
		"config set hz 10 MasterAuth hunter2":  "config set [REDACTED] [REDACTED] [REDACTED] [REDACTED]",
		"CONFIG SET maxmemory 100mb":           "CONFIG SET maxmemory 100mb",
		"CONFIG GET *":                         "CONFIG GET *",
		"CONFIG SET tls-key-file-pass hunter2": "CONFIG SET [REDACTED] [REDACTED]",
	} {
		assert.Equal(t, want, strings.Join(RedactCommand(strings.Fields(command)), " "))
	}
	assert.Empty(t, RedactCommand(nil))
}

func TestRedactCommand_ShortensLongArguments(t *testing.T) {
	original := []string{"SET", "key", strings.Repeat("ä", 100)}
	shortened := RedactCommand(original)
	assert.Equal(t, strings.Repeat("ä", 64)+"... (72 more bytes)", shortened[2])
	assert.Len(t, original[2], 200, "the original is unchanged")
	// One byte further on, the limit falls inside a character.
	assert.True(t, strings.HasPrefix(RedactCommand([]string{"x" + original[2]})[0], "x"+strings.Repeat("ä", 63)+"..."))
}

func TestIsSecretKey(t *testing.T) {
	for _, key := range []string{"requirepass", "masterauth", "masteruser", "tls-key-file-pass", "MASTERAUTH", "api-token"} {
		assert.True(t, IsSecretKey(key), key)
	}
	for _, key := range []string{"maxmemory", "maxmemory-policy", "save", "hz"} {
		assert.False(t, IsSecretKey(key), key)
	}
}
