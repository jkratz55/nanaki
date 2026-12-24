package commands

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

// testRef is the instance of newTestServers.
var testRef = &agentpb.InstanceRef{
	Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, Namespace: "redis", Name: "orders", Uid: "u1",
}

// newTestCluster returns a cluster with an instance and its master.
func newTestCluster(change func(pod *corev1.Pod), resource client.Object, ip string) client.Client {
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: testMaster}, Status: corev1.PodStatus{PodIP: ip}}
	change(pod)
	return fake.NewClientBuilder().WithScheme(inventory.NewScheme()).WithObjects(resource, pod).Build()
}

func ordersInstance(uid types.UID) *v1alpha1.RedisInstance {
	return &v1alpha1.RedisInstance{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "orders", UID: uid}}
}

// newTestFlusher returns a flusher for an instance whose master has the address.
func newTestFlusher(t *testing.T, address string, passwords ...string) *flusher {
	t.Helper()
	servers := newTestServers(t, address, passwords...)
	target, err := servers.resolve(t.Context(), nil)
	require.NoError(t, err)
	return &flusher{servers: servers, kubernetes: newTestCluster(func(*corev1.Pod) {}, ordersInstance("u1"), target.Pods[0].IP)}
}

// executeFlush runs a command that empties a database, or all of them.
func executeFlush(t *testing.T, f *flusher, database *int32) (map[string]any, error) {
	t.Helper()
	output, err := f.execute(t.Context(), work{
		instance: &agentpb.Instance{Ref: testRef},
		command:  &agentpb.Command{Action: &agentpb.Command_Flush{Flush: &agentpb.FlushCommand{Db: database}}},
	})
	return output.content, err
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
			assert.Equal(t, map[string]any{"masterPod": testMaster, "db": int32(3), "keysBefore": int64(3)}, result)
			assert.Equal(t, [2]int64{2, 0}, count())
			assert.Equal(t, agentpb.CommandResult_STATUS_SUCCEEDED, newResult(output{content: result}, nil, false).GetStatus(), "it can be sent")

			count = fill(t, address, password)
			result, err = executeFlush(t, f, nil)
			require.NoError(t, err)
			assert.Equal(t, map[string]any{"masterPod": testMaster, "db": nil, "keysBefore": int64(5)}, result)
			assert.Equal(t, [2]int64{0, 0}, count())
		})
	}
}

// What the Agent remembers may be out of date. The address may belong to another instance by
// now, and Dragonfly's admin port wants no password.
func TestFlusher_Execute_MakesSureThatTheAddressIsStillRight(t *testing.T) {
	address := enginetest.StartRedis(t)
	count := fill(t, address, "")
	f := newTestFlusher(t, address)
	target, err := f.resolve(t.Context(), nil)
	require.NoError(t, err)
	ip := target.Pods[0].IP
	unchanged := func(*corev1.Pod) {}
	const noMaster, notFound = agentpb.CommandResult_ERROR_CODE_NO_MASTER, agentpb.CommandResult_ERROR_CODE_NOT_FOUND
	for name, test := range map[string]struct {
		kubernetes client.Client
		want       agentpb.CommandResult_ErrorCode
	}{
		"replaced pod": {newTestCluster(unchanged, ordersInstance("u1"), "10.0.0.9"), noMaster},
		"no pod":       {newTestCluster(func(pod *corev1.Pod) { pod.Name = "another" }, ordersInstance("u1"), ip), noMaster},
		"stopping pod": {newTestCluster(func(pod *corev1.Pod) {
			pod.DeletionTimestamp, pod.Finalizers = new(metav1.Now()), []string{"example.com/x"}
		}, ordersInstance("u1"), ip), noMaster},
		"another instance": {newTestCluster(unchanged, ordersInstance("u2"), ip), notFound},
	} {
		f.kubernetes = test.kubernetes
		_, err := executeFlush(t, f, nil)
		assert.Equal(t, test.want, codeOf(t, err), name)
		assert.Equal(t, [2]int64{2, 3}, count(), name)
	}
}

func TestFlusher_Confirm_AsksWhichDragonflyPodIsTheMaster(t *testing.T) {
	resource := newDragonfly()
	resource.SetNamespace("redis")
	resource.SetName("orders")
	resource.SetUID("u1")
	ref := &agentpb.InstanceRef{Kind: agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, Namespace: "redis", Name: "orders", Uid: "u1"}
	for role, want := range map[string]bool{"master": true, "replica": false, "": false} {
		f := &flusher{kubernetes: newTestCluster(func(pod *corev1.Pod) { pod.Labels = map[string]string{"role": role} }, resource.DeepCopy(), "10.0.0.1")}
		err := f.confirm(t.Context(), ref, access.PodTarget{Name: testMaster, IP: "10.0.0.1"})
		assert.Equal(t, want, err == nil, "%s: %v", role, err)
	}
	ref.Kind = agentpb.ResourceKind_RESOURCE_KIND_UNSPECIFIED
	assert.Error(t, (&flusher{}).confirm(t.Context(), ref, access.PodTarget{}))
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
