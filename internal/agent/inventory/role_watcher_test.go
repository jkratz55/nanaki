package inventory

import (
	"context"
	"errors"
	"maps"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
)

// fakeResolver knows how to connect to every instance but one.
type fakeResolver struct{ unknown string }

func (f fakeResolver) Resolve(_ context.Context, instance *agentpb.Instance) (access.Access, error) {
	if instance.GetRef().GetName() == f.unknown {
		return access.Access{}, errors.New("no password")
	}
	return access.Access{MasterGroup: instance.GetRef().GetName()}, nil
}

func TestRoleWatcher(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		i, _ := newTestInventory(t)
		for _, key := range []instanceKey{{kindRelease, "x", "a"}, {kindRelease, "x", "b"}, {kindRedis, "x", "c"}, {kindDragonfly, "x", "d"}} {
			i.instances[key] = &agentpb.Instance{Ref: &agentpb.InstanceRef{Kind: key.kind, Namespace: key.namespace, Name: key.name}}
		}
		core, logs := observer.New(zap.WarnLevel)
		var mu sync.Mutex
		asked := map[string]int{}
		roles := access.Roles{ByPod: map[access.Pod]agentpb.Role{{Name: "p"}: agentpb.Role_ROLE_MASTER}}
		w := NewRoleWatcher(i, nil, config.SamplerConfig{Concurrency: 1, PodTimeout: 7 * time.Second}, zap.New(core))
		w.resolver = fakeResolver{unknown: "b"}
		w.ask = func(_ context.Context, target access.Access, timeout time.Duration) access.Roles {
			assert.Equal(t, 7*time.Second, timeout)
			mu.Lock()
			defer mu.Unlock()
			asked[target.MasterGroup]++
			return roles
		}
		counts := func() map[string]int {
			mu.Lock()
			defer mu.Unlock()
			return maps.Clone(asked)
		}
		knows := func(name string) bool {
			i.mu.Lock()
			defer i.mu.Unlock()
			return i.roles[instanceKey{kindRelease, "x", name}].Equal(roles)
		}
		ctx, stop := context.WithCancel(t.Context())
		var running sync.WaitGroup
		running.Go(func() { w.Run(ctx) })
		synctest.Wait()
		assert.Equal(t, map[string]int{"a": 1}, counts())
		assert.True(t, knows("a"))
		assert.False(t, knows("b"))
		time.Sleep(3 * roleInterval)
		synctest.Wait()
		assert.Equal(t, map[string]int{"a": 4}, counts())
		assert.Equal(t, 1, logs.FilterMessage("cannot connect to an instance").Len(), "the same problem is logged once")
		stop()
		running.Wait()

		w.resolver = fakeResolver{}
		w.askAll(ctx)
		assert.Equal(t, 6, counts()["a"]+counts()["b"])
		assert.False(t, knows("b"), "it was interrupted")
	})
}
