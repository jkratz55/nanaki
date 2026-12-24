package redisconn

import (
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

const timeout = 5 * time.Second

func open(t *testing.T, options Options) *redis.Client {
	t.Helper()
	options.Timeout = timeout
	client, err := Open(t.Context(), options)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, client.Close()) })
	return client
}

// One Redis server serves all tests of this package that need one.
func TestOpen_AndEverythingElseWorksWithRedis(t *testing.T) {
	first, second := secret.New("first-password"), secret.New("second-password")
	address := enginetest.StartRedis(t, "--requirepass", first.Reveal())
	client := open(t, Options{Address: address, Passwords: []secret.Value{second, first}})

	t.Run("refuses wrong passwords", func(t *testing.T) {
		_, err := Open(t.Context(), Options{Address: address, Passwords: []secret.Value{second}, Timeout: timeout})
		require.ErrorContains(t, err, "WRONGPASS")
		_, err = Open(t.Context(), Options{Address: address, Timeout: timeout})
		assert.ErrorContains(t, err, "NOAUTH")
	})
	t.Run("info", func(t *testing.T) {
		info, err := ReadInfo(t.Context(), client)
		require.NoError(t, err)
		assert.Equal(t, "8.12.2", info["server"]["redis_version"])
		assert.Equal(t, RoleMaster, info.Replication().Role)
	})
	t.Run("two passwords at once", func(t *testing.T) {
		require.NoError(t, AddPassword(t.Context(), client, second))
		require.NoError(t, AddPassword(t.Context(), client, second), "again")
		open(t, Options{Address: address, Passwords: []secret.Value{first}})
		open(t, Options{Address: address, Passwords: []secret.Value{second}})
		assert.NoError(t, SetMasterPassword(t.Context(), client, second))
	})
	t.Run("errors do not repeat the password", func(t *testing.T) {
		err := AddPassword(t.Context(), client, secret.New("not allowed\x00here"))
		if err != nil {
			assert.NotContains(t, err.Error(), "not allowed")
		}
	})
	t.Run("slow log without credentials", func(t *testing.T) {
		require.NoError(t, client.ConfigSet(t.Context(), "slowlog-log-slower-than", "0").Err())
		require.NoError(t, SetMasterPassword(t.Context(), client, first))
		entries, err := ReadSlowLog(t.Context(), client, 50)
		require.NoError(t, err)
		require.NotEmpty(t, entries)
		for _, entry := range entries {
			assert.NotContains(t, entry.Command, first.Reveal())
		}
	})
	t.Run("configuration without credentials", func(t *testing.T) {
		config, err := ReadConfig(t.Context(), client)
		require.NoError(t, err)
		assert.Equal(t, "0", config["slowlog-log-slower-than"])
		assert.NotContains(t, config, "requirepass")
		assert.NotContains(t, config, "masterauth")
	})
	t.Run("clients", func(t *testing.T) {
		clients, err := ReadClients(t.Context(), client)
		require.NoError(t, err)
		require.NotEmpty(t, clients)
		assert.NotEmpty(t, clients[0]["addr"])
	})
	t.Run("a database is flushed alone", func(t *testing.T) {
		third := open(t, Options{Address: address, Passwords: []secret.Value{first}, DB: 3})
		require.NoError(t, client.Set(t.Context(), "a", 1, 0).Err())
		require.NoError(t, third.Set(t.Context(), "b", 1, 0).Err())
		require.NoError(t, third.FlushDBAsync(t.Context()).Err())
		info, err := ReadInfo(t.Context(), client, "keyspace")
		require.NoError(t, err)
		assert.EqualValues(t, 1, info.Keys())
		require.NoError(t, client.FlushAllAsync(t.Context()).Err())
	})
	t.Run("unknown commands are recognised", func(t *testing.T) {
		assert.True(t, IsUnsupported(client.Do(t.Context(), "NOSUCH").Err()))
		assert.True(t, IsUnsupported(client.Do(t.Context(), "LATENCY", "NOSUCH").Err()))
		assert.False(t, IsUnsupported(client.Do(t.Context(), "GET").Err()))
		assert.False(t, IsUnsupported(t.Context().Err()))
	})
}

func TestOpen_GivesUpOnAServerThatIsNotThere(t *testing.T) {
	_, err := Open(t.Context(), Options{Address: "127.0.0.1:1", Timeout: timeout})
	assert.ErrorContains(t, err, "connect to 127.0.0.1:1")

	// Nobody has this address, and most networks do not even say so (RFC 5737).
	began := time.Now()
	_, err = Open(t.Context(), Options{Address: "192.0.2.1:6379", Timeout: 300 * time.Millisecond})
	require.Error(t, err)
	assert.Less(t, time.Since(began), 600*time.Millisecond, "there is a single attempt")
}

func TestOptions_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, Options{Passwords: []secret.Value{secret.New("hunter2")}}, "hunter2")
}
