package catalog

import (
	"testing"

	"github.com/oapi-codegen/nullable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func TestCreateConfigKey_Validates(t *testing.T) {
	store := dbtest.NewStore(t)
	number := nullable.NewNullableWithValue[int64]
	for _, test := range []struct {
		key    string
		kind   instancespec.ValueType
		change func(in *ConfigKeyInput)
		want   []string // nil if it is fine
	}{
		{"hz", "int", func(in *ConfigKeyInput) { in.Min, in.Max = number(1), number(500) }, nil},
		{"lfu-decay-time", "int", func(*ConfigKeyInput) {}, nil},
		{"syslog-ident", "string", func(in *ConfigKeyInput) { in.Pattern = nullable.NewNullableWithValue("[a-z]+") }, nil},
		{"loglevel", "enum", func(in *ConfigKeyInput) { in.EnumValues = &[]string{"notice", "warning"} }, nil},
		{"requirepass", "string", func(*ConfigKeyInput) {}, []string{"key config_key_not_allowed"}},
		{"tls-port", "int", func(*ConfigKeyInput) {}, []string{"key config_key_not_allowed"}},
		{"HZ", "int", func(*ConfigKeyInput) {}, []string{"key config_key_not_allowed"}},
		{"a", "float", func(*ConfigKeyInput) {}, []string{"valueType invalid_value"}},
		{"a", "int", func(in *ConfigKeyInput) { in.Min, in.Max = number(2), number(1) }, []string{"max invalid_value"}},
		{"a", "string", func(in *ConfigKeyInput) { in.Min, in.Max = number(1), number(2) }, []string{"min invalid_value", "max invalid_value"}},
		{"a", "bool", func(*ConfigKeyInput) {}, []string{"valueType invalid_value"}}, // Redis does not know true and false.
		{"cluster_announce", "bool", func(in *ConfigKeyInput) { in.Engine = new(instancespec.EngineDragonfly) }, nil},
		{"a", "int", func(in *ConfigKeyInput) {
			in.EnumValues, in.Pattern = &[]string{"1"}, nullable.NewNullableWithValue("1")
		}, []string{"enumValues invalid_value", "pattern invalid_value"}},
		{"a", "string", func(in *ConfigKeyInput) { in.Pattern = nullable.NewNullableWithValue("[a") }, []string{"pattern invalid_value"}},
		{"a", "enum", func(*ConfigKeyInput) {}, []string{"enumValues required"}},
		{"a", "enum", func(in *ConfigKeyInput) { in.EnumValues = &[]string{"x", "x", "y\nz"} },
			[]string{"enumValues duplicate", "enumValues invalid_value"}},
		{"a", "int", func(in *ConfigKeyInput) { in.Status = new(instancespec.StatusDeprecated) }, []string{"status invalid_value"}},
		{"timeout", "int", func(*ConfigKeyInput) {}, []string{}}, // exists
	} {
		in := ConfigKeyInput{Engine: new(instancespec.EngineRedis), Key: &test.key, ValueType: &test.kind}
		test.change(&in)
		_, err := commit(t, store, func(tx *db.Tx) (dbgen.ConfigKey, error) { return CreateConfigKey(t.Context(), tx, by, in) })
		switch {
		case test.want == nil:
			assert.NoError(t, err, test.key)
		case len(test.want) == 0:
			requireProblem(t, err, problem.CodeNameTaken)
		default:
			requireProblem(t, err, problem.CodeInvalid, test.want...)
		}
	}
}

func TestUpdateConfigKey(t *testing.T) {
	store := dbtest.NewStore(t)
	key, err := store.FindConfigKey(t.Context(), dbgen.FindConfigKeyParams{Engine: instancespec.EngineRedis, Key: "timeout"})
	require.NoError(t, err)
	update := func(in ConfigKeyInput) (dbgen.ConfigKey, error) {
		return commit(t, store, func(tx *db.Tx) (dbgen.ConfigKey, error) { return UpdateConfigKey(t.Context(), tx, by, key.ID, in) })
	}

	updated, err := update(ConfigKeyInput{Max: nullable.NewNullNullable[int64](), Status: new(instancespec.StatusDisabled)})
	require.NoError(t, err)
	assert.Nil(t, updated.MaxValue)
	assert.Equal(t, int64(0), *updated.MinValue)
	assert.Equal(t, instancespec.StatusDisabled, updated.Status)
	_, err = update(ConfigKeyInput{
		Engine: new(instancespec.EngineDragonfly), Key: new("other"), ValueType: new(instancespec.ValueTypeBool),
	})
	requireProblem(t, err, problem.CodeInvalid, "engine immutable_field", "key immutable_field", "valueType immutable_field")
}
