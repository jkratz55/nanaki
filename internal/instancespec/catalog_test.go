package instancespec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigKey_Accepts(t *testing.T) {
	policy := ConfigKey{Type: ValueTypeEnum, EnumValues: []string{"noeviction", "allkeys-lru"}}
	timeout := ConfigKey{Type: ValueTypeInt, Min: new(int64(-1)), Max: new(int64(86400))}
	unbounded := ConfigKey{Type: ValueTypeInt}
	cacheMode := ConfigKey{Type: ValueTypeBool}
	events := ConfigKey{Type: ValueTypeString, Pattern: `[KEg$lshzxetdmnA]{0,16}`}
	free := ConfigKey{Type: ValueTypeString}
	tests := []struct {
		name   string
		key    ConfigKey
		value  string
		accept bool
	}{
		{"enum member", policy, "allkeys-lru", true},
		{"enum is case-sensitive", policy, "ALLKEYS-LRU", false},
		{"number", timeout, "300", true},
		{"smallest number", timeout, "-1", true},
		{"below the minimum", timeout, "-2", false},
		{"above the maximum", timeout, "86401", false},
		{"unbounded number", unbounded, "9223372036854775807", true},
		{"number too large to represent", unbounded, "9223372036854775808", false},
		{"number with a unit", timeout, "300s", false},
		{"number with a leading zero", timeout, "0300", false},
		{"number with a sign", timeout, "+300", false},
		{"empty number", timeout, "", false},
		{"boolean", cacheMode, "true", true},
		{"boolean spelled differently", cacheMode, "yes", false},
		{"matching text", events, "Ex", true},
		{"empty text", events, "", true},
		{"the pattern covers the whole value", events, "Ex; other", false},
		{"any text", free, "anything at all", true},
		{"unknown type", ConfigKey{Type: "list"}, "a", false},
		{"broken pattern", ConfigKey{Type: ValueTypeString, Pattern: "("}, "a", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.key.Accepts(tt.value)
			if tt.accept {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
