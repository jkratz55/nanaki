package commands

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

const testPassword = "first-password"

func connect(t *testing.T, address string) *redis.Client {
	t.Helper()
	client, err := redisconn.Open(t.Context(), redisconn.Options{
		Address: address, Passwords: []secret.Value{secret.New(testPassword)}, Timeout: 10 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

// useSecrets makes a server log commands with credentials, and others that are unusual.
func useSecrets(t *testing.T, server *redis.Client) {
	t.Helper()
	for _, command := range [][]any{
		{"CONFIG", "SET", "requirepass", testPassword},
		{"CONFIG", "SET", "masterauth", testPassword},
		{"AUTH", testPassword},
		{"AUTH", "default", testPassword},
		{"HELLO", "2", "AUTH", "default", testPassword},
		{"ACL", "SETUSER", "somebody", ">" + testPassword},
		{"SET", "\xff\x00binary", strings.Repeat("x", 1000)},
	} {
		require.NoError(t, server.Do(t.Context(), command...).Err(), "%v", command)
	}
}

func TestServerSource_Ask_Redis(t *testing.T) {
	address := enginetest.StartRedis(t, "--requirepass", testPassword, "--slowlog-log-slower-than", "0",
		"--latency-monitor-threshold", "5", "--enable-debug-command", "yes")
	d := &diagnoser{server: serverSource{servers: newTestServers(t, address, testPassword)}}
	instance := newTestInstance(agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE)
	server := connect(t, address)
	useSecrets(t, server)
	require.NoError(t, server.Do(t.Context(), "DEBUG", "SLEEP", "0.02").Err())

	ask := func(t *testing.T, diagnostic engine.Diagnostic, params map[string]any) map[string]any {
		t.Helper()
		data, err := diagnose(t, d, instance, diagnostic, "", params)
		require.NoError(t, err)
		assert.NotContains(t, asJSON(t, data), testPassword)
		return data
	}
	t.Run("info", func(t *testing.T) {
		data := ask(t, engine.DiagnosticInfo, nil)
		assert.Equal(t, "8.12.2", data["sections"].(map[string]any)["server"].(map[string]any)["redis_version"])
		assert.Contains(t, data["raw"], "# Commandstats", "plain INFO leaves this out")
	})
	t.Run("slowlog", func(t *testing.T) {
		data := ask(t, engine.DiagnosticSlowlog, map[string]any{"count": 100})
		requireSlowlog(t, data)
		latest := data["entries"].([]any)[0].(map[string]any)
		for _, entry := range data["entries"].([]any) {
			if entry.(map[string]any)["command"].([]any)[0] == "DEBUG" {
				latest = entry.(map[string]any)
			}
		}
		assert.GreaterOrEqual(t, latest["durationMicros"], 20_000.0)
	})
	t.Run("slowlog with a count", func(t *testing.T) {
		data := ask(t, engine.DiagnosticSlowlog, map[string]any{"count": 2})
		assert.Len(t, data["entries"], 2)
		assert.Greater(t, data["length"], 2.0)
	})
	t.Run("latency", func(t *testing.T) {
		data := ask(t, engine.DiagnosticLatency, nil)
		require.NotEmpty(t, data["latest"])
		assert.GreaterOrEqual(t, data["latest"].([]any)[0].(map[string]any)["maxMs"], 20.0)
		assert.Contains(t, data["doctor"], "latency spikes")
		assert.Nil(t, data["history"])
		data = ask(t, engine.DiagnosticLatency, map[string]any{"event": "command"})
		require.NotEmpty(t, data["history"])
		assert.GreaterOrEqual(t, data["history"].([]any)[0].(map[string]any)["ms"], 20.0)
		assert.Equal(t, []any{}, ask(t, engine.DiagnosticLatency, map[string]any{"event": "fork"})["history"])
	})
	t.Run("memory", func(t *testing.T) {
		stats := ask(t, engine.DiagnosticMemoryStats, nil)["stats"].(map[string]any)
		assert.Equal(t, 1.0, stats["keys.count"])
		assert.Contains(t, stats["db.0"], "overhead.hashtable.main")
		assert.NotEmpty(t, ask(t, engine.DiagnosticMemoryDoctor, nil)["report"])
	})
	t.Run("clients", func(t *testing.T) { requireClients(t, ask(t, engine.DiagnosticClientList, nil)) })
	t.Run("config", func(t *testing.T) {
		config := ask(t, engine.DiagnosticConfig, nil)["config"].(map[string]any)
		assert.Equal(t, "5", config["latency-monitor-threshold"])
		assert.NotContains(t, config, "requirepass")
	})
}

func TestServerSource_Ask_Dragonfly(t *testing.T) {
	address, admin := enginetest.StartDragonfly(t, testPassword)
	servers := newTestServers(t, admin)
	target := servers.resolver.(*fakeResolver)
	target.access.Kind, target.access.Pods[0].Role = agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, agentpb.Role_ROLE_MASTER
	d := &diagnoser{server: serverSource{servers: servers}}
	instance := newTestInstance(agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY)
	server := connect(t, address)
	require.NoError(t, server.ConfigSet(t.Context(), "slowlog_log_slower_than", "0").Err())
	useSecrets(t, server)

	for _, diagnostic := range engine.Diagnostics(instancespec.EngineDragonfly) {
		if _, isServers := serverReaders[diagnostic]; !isServers {
			continue
		}
		t.Run(string(diagnostic), func(t *testing.T) {
			data, err := diagnose(t, d, instance, diagnostic, testMaster, nil)
			require.NoError(t, err)
			assert.NotContains(t, asJSON(t, data), testPassword)
			switch diagnostic {
			case engine.DiagnosticInfo:
				assert.Equal(t, "df-v2.2.1", data["sections"].(map[string]any)["server"].(map[string]any)["dragonfly_version"])
				assert.Contains(t, data["raw"], "# Latencystats", "this is only in INFO all")
			case engine.DiagnosticSlowlog:
				requireSlowlog(t, data)
			case engine.DiagnosticClientList:
				requireClients(t, data)
			default:
				assert.NotEmpty(t, data["stats"] != nil || data["config"] != nil)
			}
		})
	}
}

func requireSlowlog(t *testing.T, data map[string]any) {
	t.Helper()
	commands := map[string][]any{}
	for _, entry := range data["entries"].([]any) {
		fields := entry.(map[string]any)
		command := fields["command"].([]any)
		name := strings.ToUpper(command[0].(string))
		commands[name] = append(commands[name], command[1:])
		if name == "AUTH" { // The modules of Redis run commands too, and have no address.
			assert.NotEmpty(t, fields["clientAddr"])
		}
	}
	require.NotEmpty(t, commands["AUTH"])
	for _, arguments := range commands["AUTH"] {
		for _, argument := range arguments.([]any) {
			assert.Equal(t, "[REDACTED]", argument)
		}
	}
	require.NotEmpty(t, commands["SET"])
	assert.Contains(t, commands["SET"][0].([]any)[0], "binary")
	assert.Contains(t, commands["SET"][0].([]any)[1], "more bytes")
}

func requireClients(t *testing.T, data map[string]any) {
	t.Helper()
	clients := data["clients"].([]any)
	require.NotEmpty(t, clients)
	assert.EqualValues(t, len(clients), data["total"])
	first := clients[0].(map[string]any)
	assert.NotEmpty(t, first["id"])
	assert.NotEmpty(t, first["addr"])
	assert.NotContains(t, first, "idle", "it is in idleSeconds")
	assert.Contains(t, first, "laddr", "what the contract does not name is passed on")
}

func TestReadClients_ReturnsTheFirstThousand(t *testing.T) {
	address := enginetest.StartRedis(t, "--maxclients", "2000")
	for range maxClients + 1 {
		client := redis.NewClient(&redis.Options{Addr: address, PoolSize: 1, DisableIdentity: true})
		t.Cleanup(func() { _ = client.Close() })
		require.NoError(t, client.Ping(t.Context()).Err())
	}
	data, err := readClients(t.Context(), connect(t, address), question{})
	require.NoError(t, err)
	assert.Len(t, data.(map[string]any)["clients"], maxClients)
	assert.EqualValues(t, maxClients+2, data.(map[string]any)["total"])
}

func TestDescribeClient(t *testing.T) {
	assert.Equal(t, map[string]any{
		"id": "7", "addr": "", "name": "", "cmd": "", "flags": "", "ageSeconds": 12, "idleSeconds": 3, "db": 1, "resp": "2",
	}, describeClient(redisconn.ConnectedClient{"id": "7", "age": "12", "idle": "3", "db": "1", "resp": "2"}))
}

func TestServerSource_Ask_ExplainsWhyNot(t *testing.T) {
	instance := newTestInstance(agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE)
	ask := func(s servers, pod string) error {
		_, err := diagnose(t, &diagnoser{server: serverSource{servers: s}}, instance, engine.DiagnosticConfig, pod, nil)
		return err
	}
	t.Run("without a master", func(t *testing.T) {
		t.Parallel()
		s := newTestServers(t, enginetest.StartRedis(t))
		s.askRoles = noMaster
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NO_MASTER, codeOf(t, ask(s, "")))
		assert.NoError(t, ask(s, testMaster), "whoever chooses a pod needs no master")
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_ENGINE_UNREACHABLE, codeOf(t, ask(s, testReplica)), "it has no address")
	})
	t.Run("without the command", func(t *testing.T) {
		t.Parallel()
		s := newTestServers(t, enginetest.StartRedis(t, "--rename-command", "CONFIG", ""))
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, codeOf(t, ask(s, "")))
	})
	t.Run("without a server", func(t *testing.T) {
		t.Parallel()
		s := newTestServers(t, "127.0.0.1:1")
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_ENGINE_UNREACHABLE, codeOf(t, ask(s, "")))
		s.resolver = &fakeResolver{err: fmt.Errorf("orders: %w", access.ErrNoPassword)}
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NO_CREDENTIALS, codeOf(t, ask(s, "")))
	})
}
