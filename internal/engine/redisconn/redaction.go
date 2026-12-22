package redisconn

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	redacted = "[REDACTED]"
	// maxArgumentLength limits an argument in bytes. Slow commands are often
	// large ones.
	maxArgumentLength = 128
)

// secretWords mark a configuration key as holding a credential. They cover
// requirepass, masterauth, masteruser, tls-key-file-pass and the like.
var secretWords = []string{"pass", "auth", "secret", "token", "masteruser"}

// IsSecretKey reports whether a configuration key may hold a credential.
func IsSecretKey(key string) bool {
	key = strings.ToLower(key)
	return slices.ContainsFunc(secretWords, func(word string) bool { return strings.Contains(key, word) })
}

// RedactCommand returns a command for display: without credentials, and with
// long arguments shortened. The original is not changed.
func RedactCommand(command []string) []string {
	result := slices.Clone(command)
	for i := range result {
		if i >= firstSecret(command) {
			result[i] = redacted
		} else {
			result[i] = shorten(result[i])
		}
	}
	return result
}

// firstSecret returns the index of the first argument to hide, or the length of
// the command if there is nothing to hide.
func firstSecret(command []string) int {
	if len(command) == 0 {
		return 0
	}
	switch strings.ToUpper(command[0]) {
	case "AUTH", "HELLO", "MIGRATE":
		return 1
	case "ACL":
		return 2
	case "CONFIG":
		// CONFIG SET key value [key value ...]
		if slices.ContainsFunc(command[1:], IsSecretKey) {
			return 2
		}
	}
	return len(command)
}

func shorten(argument string) string {
	if len(argument) <= maxArgumentLength {
		return argument
	}
	end := maxArgumentLength
	for end > 0 && !utf8.RuneStart(argument[end]) {
		end--
	}
	return fmt.Sprintf("%s... (%d more bytes)", argument[:end], len(argument)-end)
}
