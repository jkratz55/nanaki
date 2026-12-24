package integration

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/chart"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

// variants is how often the engines are started, each time with the next of the values
// that a setting has. No setting that comes with Nanaki has more than this many.
const variants = 8

// A value that the Portal accepts and the engine does not keeps an instance from starting.
// So the engines start with every value at the limits of the settings that come with Nanaki.
func TestSettings_AreUnderstoodByTheEngines(t *testing.T) {
	rows, err := dbtest.NewStore(t).ListConfigKeys(t.Context())
	require.NoError(t, err)
	for variant := range variants {
		settings := map[instancespec.Engine]map[string]string{instancespec.EngineRedis: {}, instancespec.EngineDragonfly: {}}
		for _, row := range rows {
			values := extremes(t, row)
			settings[row.Engine][row.Key] = values[variant%len(values)]
		}
		t.Run("redis "+strconv.Itoa(variant), func(t *testing.T) {
			t.Parallel()
			ping(t, enginetest.StartRedisWithFile(t, redisConf(t, settings[instancespec.EngineRedis])), "replace-default-auth")
		})
		t.Run("dragonfly "+strconv.Itoa(variant), func(t *testing.T) {
			t.Parallel()
			var arguments []string
			for key, value := range settings[instancespec.EngineDragonfly] {
				arguments = append(arguments, "--"+key+"="+value)
			}
			address, _ := enginetest.StartDragonfly(t, "secret", arguments...)
			ping(t, address, "secret")
		})
	}
}

// extremes returns the values of a setting where mistakes are likely.
func extremes(t *testing.T, row dbgen.ConfigKey) (values []string) {
	t.Helper()
	switch row.ValueType {
	case instancespec.ValueTypeEnum:
		values = row.EnumValues
	case instancespec.ValueTypeBool:
		values = []string{"true", "false"}
	case instancespec.ValueTypeInt:
		values = []string{strconv.FormatInt(*row.MinValue, 10), strconv.FormatInt(*row.MaxValue, 10)}
	case instancespec.ValueTypeString:
		require.Equal(t, "notify-keyspace-events", row.Key, "add examples for the new setting")
		values = []string{"", "KEA", "Ex", "Kg$lshzxetdmnA"}
	}
	entry := instancespec.ConfigKey{
		Key: row.Key, Type: row.ValueType, EnumValues: row.EnumValues, Min: row.MinValue, Max: row.MaxValue, Status: row.Status,
	}
	if row.Pattern != nil {
		entry.Pattern = *row.Pattern
	}
	for _, value := range values {
		require.NoError(t, entry.Accepts(value), row.Key)
	}
	require.LessOrEqual(t, len(values), variants, row.Key)
	return values
}

// redisConf returns the redis.conf that the Controller makes for an instance.
func redisConf(t *testing.T, settings map[string]string) string {
	t.Helper()
	embedded, err := chart.Load()
	require.NoError(t, err)
	instance := redistest.NewInstance()
	instance.Spec.Config = map[string]v1alpha1.ConfigValue{}
	for key, value := range settings {
		instance.Spec.Config[key] = v1alpha1.ConfigValue(value)
	}
	objects, err := chart.NewBuilder(embedded, "nanaki-system").Build(t.Context(), chart.ValuesInput{
		Instance: instance, Config: config.Default(), CredentialsSecret: naming.CredentialsSecret(instance.Name),
		FinalizedCredVersion: 1, AcceptedCredVersion: 1, EffectiveStorage: instance.Spec.Persistence.Size, KubeVersion: "v1.37.0",
	})
	require.NoError(t, err)
	for _, object := range objects {
		data, _ := object.Object["data"].(map[string]any)
		if file, isText := data["redis.conf"].(string); isText {
			assert.Contains(t, file, "notify-keyspace-events ")
			return strings.ReplaceAll(file, "\r", "")
		}
	}
	require.Fail(t, "the instance has no redis.conf")
	return ""
}

// ping checks that the server lets clients in.
func ping(t *testing.T, address, password string) {
	t.Helper()
	client, err := redisconn.Open(t.Context(), redisconn.Options{Address: address, Passwords: []secret.Value{secret.New(password)}})
	require.NoError(t, err)
	require.NoError(t, client.Close())
}
