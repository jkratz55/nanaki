package dragonfly

import (
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

const timeout = 5 * time.Second

func open(t *testing.T, address string, passwords ...secret.Value) *redis.Client {
	t.Helper()
	client, err := redisconn.Open(t.Context(), redisconn.Options{Address: address, Passwords: passwords, Timeout: timeout})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, client.Close()) })
	return client
}

// One server serves all tests of this package.
func TestSetPassword_AndDiagnosticsWorkOnTheAdminPort(t *testing.T) {
	first, second := secret.New("first-password"), secret.New("second-password")
	clientAddress, adminAddress := enginetest.StartDragonfly(t, first.Reveal())
	connected := open(t, clientAddress, first)
	admin := open(t, adminAddress)

	t.Run("password", func(t *testing.T) {
		require.NoError(t, SetPassword(t.Context(), admin, second))
		open(t, clientAddress, second)
		_, err := redisconn.Open(t.Context(), redisconn.Options{Address: clientAddress, Passwords: []secret.Value{first}, Timeout: timeout})
		require.ErrorContains(t, err, "WRONGPASS")
		assert.NoError(t, connected.Ping(t.Context()).Err(), "whoever is connected stays connected")
		assert.Error(t, SetPassword(t.Context(), admin, secret.Value{}))
	})
	t.Run("info", func(t *testing.T) {
		info, err := redisconn.ReadInfo(t.Context(), admin, "ALL")
		require.NoError(t, err)
		assert.Equal(t, "df-v2.2.1", info["server"]["dragonfly_version"])
		assert.Equal(t, redisconn.RoleMaster, info.Replication().Role)
	})
	t.Run("slow log", func(t *testing.T) {
		require.NoError(t, admin.ConfigSet(t.Context(), "slowlog_log_slower_than", "0").Err())
		require.NoError(t, SetPassword(t.Context(), admin, second))
		entries, err := redisconn.ReadSlowLog(t.Context(), admin, 50)
		require.NoError(t, err)
		for _, entry := range entries {
			assert.NotContains(t, entry.Command, second.Reveal())
		}
	})
	t.Run("configuration without credentials", func(t *testing.T) {
		config, err := redisconn.ReadConfig(t.Context(), admin)
		require.NoError(t, err)
		assert.NotEmpty(t, config)
		assert.NotContains(t, config, "requirepass")
	})
	t.Run("clients", func(t *testing.T) {
		clients, err := redisconn.ReadClients(t.Context(), admin)
		require.NoError(t, err)
		assert.NotEmpty(t, clients)
	})
	t.Run("flush", func(t *testing.T) {
		require.NoError(t, admin.Set(t.Context(), "a", 1, 0).Err())
		require.NoError(t, admin.FlushDB(t.Context()).Err())
		require.NoError(t, admin.FlushAll(t.Context()).Err())
		size, err := admin.DBSize(t.Context()).Result()
		require.NoError(t, err)
		assert.Zero(t, size)
	})
	t.Run("there is no certificate to reload without TLS", func(t *testing.T) {
		assert.ErrorContains(t, ReloadCertificate(t.Context(), admin), "can not be set")
	})
	// SPEC §6.11 says that these do not exist here.
	t.Run("unsupported diagnostics are recognised", func(t *testing.T) {
		for _, command := range [][]any{{"LATENCY", "DOCTOR"}, {"LATENCY", "HISTORY", "x"}, {"MEMORY", "DOCTOR"}} {
			err := admin.Do(t.Context(), command...).Err()
			assert.True(t, redisconn.IsUnsupported(err), "%v: %v", command, err)
		}
	})
}
