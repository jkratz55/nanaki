package audit

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncode(t *testing.T) {
	type role string
	tests := []struct {
		name    string
		details []Detail
		want    string
	}{
		{"nothing", nil, `{}`},
		{"values", []Detail{Value("role", role("owner")), Value("force", true), Value("keys", []string{"a"})},
			`{"role": "owner", "force": true, "keys": ["a"]}`},
		{"change", []Detail{Change("memoryMb", 1024, 2048)}, `{"memoryMb": {"before": 1024, "after": 2048}}`},
		{"characters PostgreSQL refuses", []Detail{Value("name", "a\x00b\xff")}, `{"name": "a\ufffdb\ufffd"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := encode(tt.details)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(got))
		})
	}

	_, err := encode([]Detail{Value("a", 1), Value("a", 2)})
	assert.ErrorContains(t, err, `two details are called "a"`)
}

func TestUserAgent(t *testing.T) {
	assert.Equal(t, "curl/8", userAgent("curl/8"))
	assert.Equal(t, "a\ufffdb", userAgent("a\x00b"))
	assert.Equal(t, strings.Repeat("x", maxUserAgent), userAgent(strings.Repeat("x", 100_000)))
	assert.Equal(t, strings.Repeat("x", maxUserAgent-1)+"\ufffd", userAgent(strings.Repeat("x", maxUserAgent-1)+"é"),
		"cut within a character")
}
