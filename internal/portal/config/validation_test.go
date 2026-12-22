package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidation_HTTPURL(t *testing.T) {
	tests := []struct {
		value   string
		devMode bool
		ok      bool
	}{
		{value: "https://keycloak.example.com/realms/platform", ok: true},
		{value: "http://localhost:18080/realms/nanaki", devMode: true, ok: true},
		{value: "http://localhost:18080/realms/nanaki"},
		{value: ""},
		{value: "https://"},
		{value: "ftp://example.com", devMode: true},
		{value: "https://user@example.com"},
		{value: "https://example.com?a=b"},
		{value: "://"},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			v := &validation{devMode: tt.devMode}
			v.httpURL("key", tt.value)
			assert.Equal(t, tt.ok, v.err() == nil, "%v", v.err())
		})
	}
}

func TestValidation_ErrDoesNotRepeatValues(t *testing.T) {
	v := &validation{}
	v.httpURL("auth.oidc.issuerUrl", "s3cr3t in the wrong place")
	v.email("gitops.author.email", "s3cr3t")
	v.cidr("http.trustedProxyCidrs", "s3cr3t")

	assert.Len(t, v.problems, 3)
	assert.NotContains(t, v.err().Error(), "s3cr3t")
}

func TestValidation_Email(t *testing.T) {
	for value, ok := range map[string]bool{
		"admin@example.com": true, "Admin <admin@example.com>": false, "admin": false, "": false,
	} {
		v := &validation{}
		v.email("key", value)
		assert.Equal(t, ok, v.err() == nil, value)
	}
}
