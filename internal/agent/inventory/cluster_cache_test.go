package inventory

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

var allCapabilities = Capabilities{RedisInstances: true, Dragonflies: true, Certificates: true}

// queue is an outbox that a test can wait on.
type queue chan string

func (q queue) AddUpdate(instance *agentpb.Instance) {
	q <- instance.GetRef().GetNamespace() + "/" + instance.GetRef().GetName() + " " + instance.GetPhase().String()
}

func (q queue) AddRemoval(ref *agentpb.InstanceRef, _ time.Time) {
	q <- "remove " + ref.GetNamespace() + "/" + ref.GetName()
}

// next returns the next n messages, sorted.
func (q queue) next(t *testing.T, n int) []string {
	t.Helper()
	var messages []string
	for range n {
		select {
		case message := <-q:
			messages = append(messages, message)
		case <-time.After(15 * time.Second):
			require.FailNow(t, "a message is missing", "got %v", messages)
		}
	}
	slices.Sort(messages)
	return messages
}

func newBarePod(namespace, name string, labels map[string]string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, Labels: labels},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "redis", Image: "redis:8"}}},
	}
}

func newBareRelease(namespace string) *appsv1.StatefulSet {
	labels := map[string]string{"app": "redis-ha", "release": "a"}
	return &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "a-redis-ha-server", Labels: labels},
		Spec: appsv1.StatefulSetSpec{
			Selector: &metav1.LabelSelector{MatchLabels: labels}, ServiceName: "a-redis-ha",
			Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: newBarePod("", "", nil).Spec},
		},
	}
}

func newBareDragonfly(t *testing.T, name string) *unstructured.Unstructured {
	t.Helper()
	object, err := foreignapi.ToUnstructured(&foreignapi.Dragonfly{
		TypeMeta:   metav1.TypeMeta{APIVersion: foreignapi.DragonflyGVK.GroupVersion().String(), Kind: foreignapi.DragonflyGVK.Kind},
		ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: name}, Spec: foreignapi.DragonflySpec{Replicas: 2},
	})
	require.NoError(t, err)
	return object
}

// newValidRedisInstance returns one that the API server accepts.
func newValidRedisInstance(namespace, name string) *v1alpha1.RedisInstance {
	instance := newRedisInstance()
	instance.ObjectMeta = metav1.ObjectMeta{Namespace: namespace, Name: name}
	instance.Spec.TLS = nil
	instance.Spec.Persistence.StorageClassName = "standard"
	return instance
}

// TestNewClusterCache runs the whole Inventory against an API server.
func TestNewClusterCache(t *testing.T) {
	restConfig := kubetest.StartServer(t, "api/crds", "test/fixtures/crds")
	kube := kubetest.NewClient(t, restConfig, NewScheme())
	for _, namespace := range []string{"redis", "legacy", "unwatched"} {
		require.NoError(t, kube.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}))
	}
	dragonflyLabels := map[string]string{"app": "d", "app.kubernetes.io/name": "dragonfly"}
	managedLabels := map[string]string{naming.LabelInstance: "m", naming.LabelComponent: "redis", "app": "redis-ha", "app.kubernetes.io/name": "dragonfly"}
	for _, object := range []client.Object{
		newBareRelease("legacy"), newBareRelease("unwatched"), newBareDragonfly(t, "d"),
		newValidRedisInstance("redis", "m"), newValidRedisInstance("unwatched", "m"),
		newBarePod("redis", "d-0", dragonflyLabels), newBarePod("redis", "m-server-0", managedLabels),
		newBarePod("legacy", "a-redis-ha-haproxy-1", map[string]string{"app": "redis-ha-haproxy", "release": "a"}),
		newBarePod("redis", "unrelated", map[string]string{"app": "web"}), newBarePod("redis", "bare", nil),
	} {
		require.NoError(t, kube.Create(t.Context(), object), "%T %s", object, object.GetName())
	}

	settings, news := config.Default(), make(queue, 100)
	settings.WatchNamespaces = []string{"redis", "legacy"}
	i, err := New(settings, Dependencies{
		Kubernetes: restConfig, Capabilities: allCapabilities, Outbox: news, Metrics: prometheus.NewRegistry(), Logger: zaptest.NewLogger(t),
	})
	require.NoError(t, err)
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- i.Run(ctx) }()
	// Nobody looks after the StatefulSet here.
	assert.Equal(t, []string{"legacy/a-redis-ha PHASE_UPDATING", "redis/d PHASE_PENDING", "redis/m PHASE_PENDING"}, news.next(t, 3))
	<-i.Synced()
	found, err := i.source.read(t.Context())
	require.NoError(t, err)
	var pods []string
	for _, namespace := range found.pods {
		for _, pod := range namespace {
			pods = append(pods, pod.Name)
		}
	}
	assert.ElementsMatch(t, []string{"d-0", "m-server-0", "a-redis-ha-haproxy-1"}, pods, "each once")

	require.NoError(t, kube.Create(t.Context(), newBareDragonfly(t, "e")))
	assert.Equal(t, []string{"redis/e PHASE_PENDING"}, news.next(t, 1))
	require.NoError(t, kube.Delete(t.Context(), newBareRelease("legacy")))
	assert.Equal(t, []string{"remove legacy/a-redis-ha"}, news.next(t, 1))
	assert.Len(t, i.Instances(), 3)
	service := &corev1.Service{}
	assert.Error(t, i.Cached().Get(t.Context(), client.ObjectKey{Namespace: "redis", Name: "none"}, service))
	assert.Error(t, i.Cached().Get(t.Context(), client.ObjectKey{Namespace: "redis", Name: "m"}, &corev1.Secret{}), "Secrets are not watched")

	stop()
	select {
	case err := <-stopped:
		assert.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
	assert.Empty(t, news)
}

func TestPodSelectors(t *testing.T) {
	settings := config.Default().Discovery
	settings.RedisHA.AppLabelValues = []string{"redis-ha", "cache"}
	selectors := podSelectors(settings, allCapabilities)
	for name, set := range map[string]labels.Set{
		"managed": {naming.LabelInstance: "a", "app": "redis-ha", "app.kubernetes.io/name": "dragonfly"},
		"release": {"app": "cache"}, "proxy": {"app": "redis-ha-haproxy"}, "dragonfly": {"app.kubernetes.io/name": "dragonfly"},
	} {
		matching := 0
		for _, selector := range selectors {
			if selector.Matches(set) {
				matching++
			}
		}
		assert.Equal(t, 1, matching, name)
	}
	assert.Len(t, podSelectors(settings, Capabilities{}), 2)
	settings.RedisHA.Enabled, settings.Dragonfly = false, false
	assert.Len(t, podSelectors(settings, allCapabilities), 1)
}

func TestClusterCache_Kinds(t *testing.T) {
	count := func(capabilities Capabilities, dragonfly bool) int {
		c := &clusterCache{capabilities: capabilities, discovery: config.DiscoveryConfig{Dragonfly: dragonfly}}
		return len(c.kinds())
	}
	assert.Equal(t, 6, count(allCapabilities, true))
	assert.Equal(t, 5, count(allCapabilities, false))
	assert.Equal(t, 2, count(Capabilities{}, true))
}

// fakeCache has the given resources of whatever kind it is asked for.
type fakeCache struct {
	cache.Cache
	items []unstructured.Unstructured
}

func (f fakeCache) List(_ context.Context, into client.ObjectList, _ ...client.ListOption) error {
	into.(*unstructured.UnstructuredList).Items = f.items
	return nil
}

func TestClusterCache_SkipsWhatItCannotRead(t *testing.T) {
	object := func(name string, spec map[string]any) unstructured.Unstructured {
		return unstructured.Unstructured{Object: map[string]any{
			"metadata": map[string]any{"namespace": "redis", "name": name}, "spec": spec,
		}}
	}
	c := &clusterCache{capabilities: allCapabilities, discovery: config.DiscoveryConfig{Dragonfly: true}}
	found := newObjects()
	c.main = fakeCache{items: []unstructured.Unstructured{object("a", map[string]any{"replicas": "two"}), object("b", map[string]any{"replicas": int64(2)})}}
	require.NoError(t, c.readDragonflies(t.Context(), found))
	require.Len(t, found.dragonflies, 1)
	assert.Equal(t, "b", found.dragonflies[0].Name)
	assert.Contains(t, found.unreadable, types.NamespacedName{Namespace: "redis", Name: "a"})

	c.main = fakeCache{items: []unstructured.Unstructured{object("a", map[string]any{"secretName": int64(1)}), object("b", map[string]any{"secretName": "s"})}}
	require.NoError(t, c.readCertificates(t.Context(), found))
	require.Len(t, found.certificates, 1)
	assert.Equal(t, "b", found.certificates[types.NamespacedName{Namespace: "redis", Name: "s"}].Name)
}

func TestIsOwnedBy(t *testing.T) {
	owner := &metav1.ObjectMeta{UID: "1"}
	assert.True(t, isOwnedBy(&metav1.ObjectMeta{OwnerReferences: []metav1.OwnerReference{{UID: "2"}, {UID: "1"}}}, owner))
	assert.False(t, isOwnedBy(&metav1.ObjectMeta{OwnerReferences: []metav1.OwnerReference{{UID: "2"}}}, owner))
}
