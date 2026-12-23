package commands

import (
	"context"
	"errors"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

type fakeResolver struct {
	access access.Access
	err    error
}

func (r *fakeResolver) Resolve(context.Context, *agentpb.Instance) (access.Access, error) {
	return r.access, r.err
}

// newTestFlusher returns a flusher for an instance whose master has the address.
func newTestFlusher(t *testing.T, address string, passwords ...string) *flusher {
	t.Helper()
	host, port, err := net.SplitHostPort(address)
	require.NoError(t, err)
	number, err := strconv.Atoi(port)
	require.NoError(t, err)
	master := access.PodTarget{Name: "orders-redis-ha-server-1", IP: host, Ordinal: 1}
	target := access.Access{Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, Port: number, Pods: []access.PodTarget{master}}
	if len(passwords) > 0 {
		target.Password = secret.New(passwords[0])
	}
	f := newFlusher(&fakeResolver{access: target})
	f.askRoles = func(context.Context, access.Access, time.Duration) access.Roles { return access.Roles{Master: &master} }
	return f
}

// executeFlush runs a command that empties a database, or all of them.
func executeFlush(t *testing.T, f *flusher, database *int32) (map[string]any, error) {
	t.Helper()
	return f.execute(t.Context(), work{command: &agentpb.Command{Action: &agentpb.Command_Flush{Flush: &agentpb.FlushCommand{Db: database}}}})
}

// fill puts keys into the databases 0 and 3 and returns a function that counts them.
func fill(t *testing.T, address, password string) (count func() [2]int64) {
	t.Helper()
	var databases [2]*redis.Client
	for i, number := range []int{0, 3} {
		client, err := redisconn.Open(t.Context(), redisconn.Options{
			Address: address, Passwords: []secret.Value{secret.New(password)}, DB: number, Timeout: 10 * time.Second,
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = client.Close() })
		databases[i] = client
		for key := range 2 + i {
			require.NoError(t, client.Set(t.Context(), strconv.Itoa(key), "value", 0).Err())
		}
	}
	return func() (keys [2]int64) {
		for i, client := range databases {
			var err error
			keys[i], err = client.DBSize(t.Context()).Result()
			require.NoError(t, err)
		}
		return keys
	}
}

func codeOf(t *testing.T, err error) agentpb.CommandResult_ErrorCode {
	t.Helper()
	known, ok := errors.AsType[*failure](err)
	require.True(t, ok, "%v", err)
	return known.code
}

// A flush of the wrong database is the worst that can happen here.
func TestFlusher_Execute_EmptiesOnlyWhatItShould(t *testing.T) {
	const password = "first-password"
	servers := map[string]func(t *testing.T) string{
		"redis": func(t *testing.T) string { return enginetest.StartRedis(t, "--requirepass", password) },
		"dragonfly": func(t *testing.T) string {
			address, _ := enginetest.StartDragonfly(t, password)
			return address
		},
	}
	for name, start := range servers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			address := start(t)
			f := newTestFlusher(t, address, password)
			count := fill(t, address, password)
			require.Equal(t, [2]int64{2, 3}, count())

			result, err := executeFlush(t, f, new(int32(3)))
			require.NoError(t, err)
			assert.Equal(t, map[string]any{"masterPod": "orders-redis-ha-server-1", "db": int32(3), "keysBefore": int64(3)}, result)
			assert.Equal(t, [2]int64{2, 0}, count())
			assert.Equal(t, agentpb.CommandResult_STATUS_SUCCEEDED, newResult(result, nil, false).GetStatus(), "it can be sent")

			count = fill(t, address, password)
			result, err = executeFlush(t, f, nil)
			require.NoError(t, err)
			assert.Equal(t, map[string]any{"masterPod": "orders-redis-ha-server-1", "db": nil, "keysBefore": int64(5)}, result)
			assert.Equal(t, [2]int64{0, 0}, count())
		})
	}
}

func TestFlusher_Execute_ExplainsWhatTheServerRefuses(t *testing.T) {
	t.Run("database", func(t *testing.T) {
		t.Parallel()
		f := newTestFlusher(t, enginetest.StartRedis(t, "--databases", "2"))
		_, err := executeFlush(t, f, new(int32(2)))
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, codeOf(t, err))
	})
	t.Run("command", func(t *testing.T) { // This is how the redis-ha chart does it.
		t.Parallel()
		f := newTestFlusher(t, enginetest.StartRedis(t, "--rename-command", "FLUSHDB", "", "--rename-command", "FLUSHALL", ""))
		for _, database := range []*int32{nil, new(int32(1))} {
			_, err := executeFlush(t, f, database)
			assert.Equal(t, agentpb.CommandResult_ERROR_CODE_COMMAND_DISABLED, codeOf(t, err))
		}
	})
	t.Run("password", func(t *testing.T) {
		t.Parallel()
		f := newTestFlusher(t, enginetest.StartRedis(t, "--requirepass", "right"), "wrong")
		_, err := executeFlush(t, f, nil)
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_AUTH_FAILED, codeOf(t, err))
		assert.NotContains(t, err.Error(), "wrong")
	})
	t.Run("replica", func(t *testing.T) {
		t.Parallel()
		f := newTestFlusher(t, enginetest.StartRedis(t, "--replicaof", "127.0.0.1", "1"))
		_, err := executeFlush(t, f, nil)
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NO_MASTER, codeOf(t, err))
	})
	t.Run("connection", func(t *testing.T) {
		t.Parallel()
		_, err := executeFlush(t, newTestFlusher(t, "127.0.0.1:1"), nil)
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_ENGINE_UNREACHABLE, codeOf(t, err))
	})
}

func TestFlusher_Execute_NeedsAMasterAndAPassword(t *testing.T) {
	f := newTestFlusher(t, "127.0.0.1:1")
	for _, database := range []int32{-1, 16} {
		_, err := executeFlush(t, f, &database)
		require.Equal(t, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, codeOf(t, err))
		assert.True(t, asFailure(err).isRejection)
	}

	f.askRoles = func(context.Context, access.Access, time.Duration) access.Roles { return access.Roles{} }
	_, err := executeFlush(t, f, nil)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NO_MASTER, codeOf(t, err))

	f.resolver = &fakeResolver{err: access.ErrNoPassword}
	_, err = executeFlush(t, f, nil)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NO_CREDENTIALS, codeOf(t, err))
	f.resolver = &fakeResolver{err: apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "orders", nil)}
	_, err = executeFlush(t, f, nil)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, codeOf(t, err))
}

func TestFlusher_FindMaster_BelievesTheDragonflyOperator(t *testing.T) {
	f := newFlusher(nil)
	target := access.Access{Kind: agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, Pods: []access.PodTarget{
		{Name: "sessions-0", Role: agentpb.Role_ROLE_REPLICA}, {Name: "sessions-1", Role: agentpb.Role_ROLE_MASTER},
	}}
	assert.Equal(t, "sessions-1", f.findMaster(t.Context(), target).Name)
	target.Pods = target.Pods[:1]
	assert.Nil(t, f.findMaster(t.Context(), target))
}
