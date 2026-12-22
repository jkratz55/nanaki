package auth

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSafeReturnTo(t *testing.T) {
	for _, value := range []string{"/", "/instances", "/instances/1?tab=metrics#top", "/a//b", "/a?next=https://example.com", "/authors"} {
		assert.Equal(t, value, SafeReturnTo(value))
	}
	for _, value := range []string{
		"", "instances", "https://evil.example", "//evil.example", "///evil.example", `/\evil.example`, `\/evil.example`,
		`/a\b`, "/\t/evil.example", "/\n/evil.example", "/a\x00", "/a\x7f", "/a\u0085", " /a", "javascript:alert(1)", "/%zz",
		"/auth/login", "/auth/callback?code=1", "/" + strings.Repeat("a", 2048),
	} {
		assert.Equal(t, "/", SafeReturnTo(value), "%q", value)
	}
}
