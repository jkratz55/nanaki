package instancespec_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
)

func TestCheckConfigKey(t *testing.T) {
	allowed := map[instancespec.Engine][]string{
		instancespec.EngineRedis:     {"maxmemory-policy", "timeout", "maxmemory-samples", "io-threads"},
		instancespec.EngineDragonfly: {"cache_mode", "slowlog_max_len", "maxmemory_policy"},
	}
	for engine, keys := range allowed {
		for _, key := range keys {
			require.NoError(t, instancespec.CheckConfigKey(engine, key), "%s %s", engine, key)
		}
	}

	refused := map[instancespec.Engine][]string{
		instancespec.EngineRedis: {
			"requirepass", "maxmemory", "tls-port", "tls-cert-file", "sentinel", "sentinel-anything", "user", "rename-command",
			"min-replicas-to-write", "min-replicas-max-lag", "min-slaves-to-write", "min-slaves-max-lag",
			"RequirePass",                // Redis ignores case, so the deny-list must not depend on it
			"timeout 0\nrequirepass",     // a second directive
			"", " timeout", "cache_mode", // malformed
		},
		instancespec.EngineDragonfly: {
			"requirepass", "tls", "tls_cert_file", "no_tls_on_admin_port", "admin_nopass", "proactor_threads", "cluster_mode",
			"--cache_mode", "cache-mode", "cache_mode=true",
		},
	}
	for engine, keys := range refused {
		for _, key := range keys {
			require.Error(t, instancespec.CheckConfigKey(engine, key), "%s %q", engine, key)
		}
	}
}

func TestCheckConfigText(t *testing.T) {
	require.NoError(t, instancespec.CheckConfigText("allkeys-lru"))
	require.NoError(t, instancespec.CheckConfigText(strings.Repeat("é", 256)), "the limit counts characters, not bytes")

	for name, value := range map[string]string{
		"line feed":       "300\nrequirepass hacked",
		"carriage return": "300\rrequirepass hacked",
		"null byte":       "300\x00",
		"tab":             "300\t",
		"next line":       "300\u0085requirepass hacked",
		"line separator":  "300\u2028requirepass hacked",
		"paragraph":       "300\u2029requirepass hacked",
		"not UTF-8":       "300\x85requirepass hacked",
		"too long":        strings.Repeat("a", 257),
	} {
		require.Error(t, instancespec.CheckConfigText(value), name)
	}
}

func TestCheckConfig(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]string
		before map[string]string // the existing instance's settings; nil when creating
		field  string
		code   instancespec.Code // "" when allowed
	}{
		{name: "none"},
		{name: "allowed", config: map[string]string{"maxmemory-policy": "noeviction", "timeout": "300"}},
		{
			name: "not on the allow-list", config: map[string]string{"io-threads": "4"},
			field: "config.io-threads", code: instancespec.CodeConfigKeyNotAllowed,
		},
		{
			name: "disabled", config: map[string]string{"activedefrag": "yes"},
			field: "config.activedefrag", code: instancespec.CodeConfigKeyNotAllowed,
		},
		{
			name: "value of the wrong kind", config: map[string]string{"timeout": "soon"},
			field: "config.timeout", code: instancespec.CodeConfigValueInvalid,
		},
		{
			name: "value with a second line", config: map[string]string{"timeout": "300\nrequirepass x"},
			field: "config.timeout", code: instancespec.CodeConfigValueInvalid,
		},
		{
			name:   "disabled but unchanged",
			config: map[string]string{"activedefrag": "yes"}, before: map[string]string{"activedefrag": "yes"},
		},
		{
			name:   "disabled and changed",
			config: map[string]string{"activedefrag": "no"}, before: map[string]string{"activedefrag": "yes"},
			field: "config.activedefrag", code: instancespec.CodeConfigKeyNotAllowed,
		},
		{
			name:   "denied although unchanged",
			config: map[string]string{"requirepass": "x"}, before: map[string]string{"requirepass": "x"},
			field: "config.requirepass", code: instancespec.CodeConfigKeyNotAllowed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := instancespectest.RedisSpec()
			spec.Config = tt.config
			var existing *instancespec.InstanceSpec
			if tt.before != nil {
				existing = new(instancespectest.RedisSpec())
				existing.Config = tt.before
			}

			problems := instancespec.Validate(spec, existing, instancespectest.NewCatalog(), instancespec.ValidateOptions{})

			if tt.code == "" {
				assert.Empty(t, problems)
				return
			}
			require.Len(t, problems, 1)
			assert.Equal(t, tt.field, problems[0].Field)
			assert.Equal(t, tt.code, problems[0].Code)
		})
	}
}

func TestCheckConfig_LimitsTheNumberOfSettings(t *testing.T) {
	spec := instancespectest.RedisSpec()
	spec.Config = map[string]string{}
	for i := range 33 {
		spec.Config[fmt.Sprintf("setting-%d", i)] = "1"
	}

	problems := instancespec.Validate(spec, nil, instancespectest.NewCatalog(), instancespec.ValidateOptions{})

	require.Len(t, problems, 1, "the settings are not checked one by one as well")
	assert.Equal(t, instancespec.CodeConfigTooManyEntries, problems[0].Code)
}
