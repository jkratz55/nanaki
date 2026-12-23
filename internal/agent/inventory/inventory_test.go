package inventory

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/foreignapi"
)

const (
	kindRedis     = agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE
	kindDragonfly = agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY
	kindRelease   = agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE
)

// fakeCluster is what the Inventory finds, and records what it reports.
type fakeCluster struct {
	mu      sync.Mutex
	objects *objects
	err     error
	reads   int
	news    []string
	// known returns what the Inventory says at the moment something is reported.
	known func() []*agentpb.Instance
}

func (f *fakeCluster) read(context.Context) (*objects, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return f.objects, f.err
}

func (f *fakeCluster) AddUpdate(instance *agentpb.Instance) {
	isKnown := false
	for _, known := range f.known() {
		isKnown = isKnown || known == instance
	}
	f.news = append(f.news, fmt.Sprintf("%s %s %t", instance.GetRef().GetName(), instance.GetPhase(), isKnown))
}

func (f *fakeCluster) AddRemoval(ref *agentpb.InstanceRef, _ time.Time) {
	f.news = append(f.news, "remove "+ref.GetName()+" "+ref.GetUid())
}

// take returns the news and forgets them.
func (f *fakeCluster) take() []string {
	defer func() { f.news = nil }()
	return f.news
}

func newTestInventory(t *testing.T) (*Inventory, *fakeCluster) {
	t.Helper()
	settings, cluster := config.Default(), &fakeCluster{objects: newObjects()}
	i := newInventory(settings, &fakeReader{}, Dependencies{
		Outbox: cluster, Metrics: prometheus.NewRegistry(), Logger: zaptest.NewLogger(t),
	})
	i.source, cluster.known = cluster, i.Instances
	return i, cluster
}

func newResource(name string, uid types.UID, phase v1alpha1.RedisInstancePhase) v1alpha1.RedisInstance {
	resource := newRedisInstance()
	resource.Name, resource.UID, resource.Status.Phase, resource.Spec.TLS = name, uid, phase, nil
	return *resource
}

func TestInventory_ReportsOnlyChanges(t *testing.T) {
	i, cluster := newTestInventory(t)
	cluster.objects.redisInstances = []v1alpha1.RedisInstance{newResource("b", "1", "Ready"), newResource("a", "2", "Ready")}
	i.refresh(t.Context())
	assert.Equal(t, []string{"a PHASE_READY true", "b PHASE_READY true"}, cluster.take())
	first := i.Instances()
	require.Len(t, first, 2)
	assert.NotNil(t, first[0].GetObservedAt())
	assert.Equal(t, 2.0, testutil.ToFloat64(i.counts.WithLabelValues("redis_instance")))
	assert.Equal(t, 0.0, testutil.ToFloat64(i.counts.WithLabelValues("dragonfly")))

	i.refresh(t.Context())
	assert.Empty(t, cluster.take())
	assert.ElementsMatch(t, first, i.Instances())

	cluster.objects.redisInstances[0].Status.Phase = v1alpha1.PhaseDegraded
	i.refresh(t.Context())
	assert.Equal(t, []string{"b PHASE_DEGRADED true"}, cluster.take())

	cluster.objects.redisInstances[0].UID = "3" // deleted and created again
	i.refresh(t.Context())
	assert.Equal(t, []string{"remove b 1", "b PHASE_DEGRADED true"}, cluster.take())

	cluster.objects.redisInstances = cluster.objects.redisInstances[:1]
	i.refresh(t.Context())
	assert.Equal(t, []string{"remove a 2"}, cluster.take())
	assert.Len(t, i.Instances(), 1)

	cluster.objects, cluster.err = newObjects(), errors.New("broken")
	i.refresh(t.Context())
	assert.Empty(t, cluster.take(), "nothing is known about the cluster")
	assert.Len(t, i.Instances(), 1)
	cluster.err = nil
	ctx, stop := context.WithCancel(t.Context())
	stop()
	i.refresh(ctx)
	assert.Empty(t, cluster.take())
}

func TestInventory_DragonfliesOutliveTheirResource(t *testing.T) {
	i, cluster := newTestInventory(t)
	key := types.NamespacedName{Namespace: "redis", Name: "a"}
	resource := &foreignapi.Dragonfly{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "a", UID: "u"}}
	cluster.objects.credentials[key] = newDragonflyCredential(false)
	i.refresh(t.Context())
	assert.Empty(t, cluster.take(), "the instance is about to be created")

	cluster.objects.dragonflies = []*foreignapi.Dragonfly{resource}
	i.refresh(t.Context())
	assert.Equal(t, []string{"a PHASE_PENDING true"}, cluster.take())

	cluster.objects.dragonflies, cluster.objects.unreadable[key] = nil, errors.New("from the future")
	i.refresh(t.Context())
	assert.Empty(t, cluster.take(), "still there")
	delete(cluster.objects.unreadable, key)

	cluster.objects.credentials[key] = newDragonflyCredential(true)
	i.refresh(t.Context())
	assert.Equal(t, []string{"a PHASE_TERMINATING true"}, cluster.take())
	assert.Equal(t, "u", i.Instances()[0].GetRef().GetUid())
	i.refresh(t.Context())
	assert.Empty(t, cluster.take())
	delete(cluster.objects.credentials, key)
	i.refresh(t.Context())
	assert.Equal(t, []string{"remove a u"}, cluster.take())

	cluster.objects.unreadable[key] = errors.New("from the future")
	i.refresh(t.Context())
	assert.Empty(t, cluster.take(), "nothing is known about it")
	cluster.objects.credentials[key] = newDragonflyCredential(true)
	i.settings.Discovery.Dragonfly = false
	i.refresh(t.Context())
	assert.Empty(t, cluster.take())
}

func TestInventory_FindsReleases(t *testing.T) {
	i, cluster := newTestInventory(t)
	statefulSet, _ := readRelease(t)
	other := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "other"}}
	cluster.objects.statefulSets = map[types.NamespacedName]*appsv1.StatefulSet{{Name: "a"}: statefulSet, {Name: "b"}: other}
	i.refresh(t.Context())
	require.Len(t, i.Instances(), 1)
	release := i.Instances()[0].GetRef()
	assert.Equal(t, "old-redis-ha", release.GetName())
	i.SetRoles(release, access.Roles{ByPod: map[access.Pod]agentpb.Role{{}: agentpb.Role_ROLE_MASTER}})
	assert.Len(t, i.wake, 1)
	<-i.wake
	i.SetRoles(release, access.Roles{ByPod: map[access.Pod]agentpb.Role{{}: agentpb.Role_ROLE_MASTER}})
	assert.Empty(t, i.wake, "that was known")

	i.settings.Discovery.RedisHA.Enabled = false
	i.refresh(t.Context())
	assert.Empty(t, i.Instances())
	assert.Empty(t, i.roles)
}

func TestInventory_KnowsWhatHasBeenReady(t *testing.T) {
	i, cluster := newTestInventory(t)
	statefulSet, around := readRelease(t)
	statefulSet.CreationTimestamp = metav1.Now()
	cluster.objects = around.objects
	cluster.objects.statefulSets[types.NamespacedName{Name: "a"}] = statefulSet
	pods := cluster.objects.pods["legacy"]
	lose := func() {
		cluster.objects.pods["legacy"] = slices.DeleteFunc(slices.Clone(pods), func(p *corev1.Pod) bool { return p.Name == "old-redis-ha-server-1" })
		i.refresh(t.Context())
	}
	lose()
	assert.Equal(t, []string{"old-redis-ha PHASE_PROVISIONING true"}, cluster.take())
	cluster.objects.pods["legacy"] = pods
	i.refresh(t.Context())
	assert.Equal(t, []string{"old-redis-ha PHASE_READY true"}, cluster.take())
	lose()
	assert.Equal(t, []string{"old-redis-ha PHASE_DEGRADED true"}, cluster.take())
	i.refresh(t.Context())
	assert.Empty(t, cluster.take(), "until the pod is back")
	assert.Len(t, i.settled, 1)

	clear(cluster.objects.statefulSets)
	i.refresh(t.Context())
	assert.Empty(t, i.settled)
}

func TestInventory_Follow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		i, cluster := newTestInventory(t)
		ctx, stop := context.WithCancel(t.Context())
		var running sync.WaitGroup
		running.Go(func() { i.follow(ctx) })
		<-i.Synced()
		synctest.Wait()
		reads := func() int {
			cluster.mu.Lock()
			defer cluster.mu.Unlock()
			return cluster.reads
		}
		assert.Equal(t, 1, reads())
		for range 5 { // All within the time to settle.
			i.changed()
			time.Sleep(settleTime / 10)
		}
		assert.Equal(t, 1, reads())
		time.Sleep(settleTime)
		assert.Equal(t, 2, reads(), "once for all changes")
		time.Sleep(refreshInterval)
		assert.Equal(t, 3, reads(), "without a change")
		assert.Len(t, i.refreshed, 1, "whoever else needs to know is told")
		i.changed()
		synctest.Wait()
		stop()
		running.Wait()
		assert.Equal(t, 3, reads())
	})
}

func TestInstanceKey_Compare(t *testing.T) {
	a := instanceKey{kindRedis, "a", "b"}
	assert.Zero(t, a.compare(a))
	assert.Negative(t, a.compare(instanceKey{kindRedis, "b", "a"}))
	assert.Negative(t, a.compare(instanceKey{kindRedis, "a", "c"}))
	assert.NotZero(t, a.compare(instanceKey{kindDragonfly, "a", "b"}))
}
