package configload

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSchema_ListsEveryKey(t *testing.T) {
	s, err := newSchema(testConfig{})
	require.NoError(t, err)

	var keys []string
	for _, entry := range s.byEnvironmentName {
		keys = append(keys, entry.key)
	}
	assert.ElementsMatch(t, []string{
		"publicUrl", "maxConns", "debug", "factor", "timeout", "scopes", "selector", "limit", "resources",
		"auth.clientId", "auth.clientSecret", "auth.clientSecretFile",
	}, keys)
	assert.Equal(t, []string{"auth.clientSecret"}, s.secrets)
}

func TestNewSchema_ReportsMistakesInTheStruct(t *testing.T) {
	type untagged struct {
		Tagged  string `koanf:"tagged"`
		Missing string
	}
	type ambiguous struct {
		First  string `koanf:"baseUrl"`
		Second string `koanf:"baseURL"`
	}
	tests := []struct {
		name   string
		config any
		want   string
	}{
		{name: "nil", config: nil, want: "want a struct"},
		{name: "field without a tag", config: untagged{}, want: "Missing has no koanf tag"},
		{name: "keys differing only in case", config: ambiguous{}, want: "indistinguishable as environment variables"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newSchema(tt.config)
			require.ErrorContains(t, err, tt.want)
		})
	}
}
