package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseServerURL(t *testing.T) {
	for text, expected := range map[string]string{
		"https://Nanaki.Example.com/":   "https://nanaki.example.com",
		"nanaki.example.com":            "https://nanaki.example.com",
		"https://example.com/nanaki//":  "https://example.com/nanaki",
		"http://localhost:8080":         "http://localhost:8080",
		"http://127.0.0.1:8080":         "http://127.0.0.1:8080",
		"http://[::1]:8080":             "http://[::1]:8080",
		"http://keycloak.localhost/kc/": "http://keycloak.localhost/kc",
	} {
		server, err := ParseServerURL(text)
		assert.NoError(t, err, text)
		assert.Equal(t, expected, server)
	}
	for _, text := range []string{
		"", "https://", "http://nanaki.example.com", "http://localhost.example.com", "http://10.0.0.1", "ftp://localhost",
		"https://user@example.com", "https://example.com?a=b", "https://example.com#a", "https://exa mple.com",
	} {
		_, err := ParseServerURL(text)
		assert.Error(t, err, text)
	}
}
