package integration

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/metrics"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

// createRedis creates the resources of an instance with one pod, and returns the instance.
func createRedis(t *testing.T, kube client.Client, password string) *v1alpha1.RedisInstance {
	t.Helper()
	instance := redistest.NewInstance()
	require.NoError(t, kube.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: instance.Namespace}}))
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: instance.Namespace, Name: naming.RedisStatefulSet(instance.Name) + "-0",
			Labels: map[string]string{naming.LabelInstance: instance.Name, naming.LabelComponent: naming.ComponentRedis},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "redis", Image: "redis:8.12.2"}}},
	}
	credentials := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: instance.Namespace, Name: naming.CredentialsSecret(instance.Name)},
		StringData: map[string]string{v1alpha1.SecretKeyPassword: password},
	}
	require.NoError(t, kube.Create(t.Context(), pod))
	pod.Status = corev1.PodStatus{Phase: corev1.PodRunning, PodIP: localAddress, PodIPs: []corev1.PodIP{{IP: localAddress}}}
	require.NoError(t, kube.Status().Update(t.Context(), pod))
	require.NoError(t, kube.Create(t.Context(), credentials))
	require.NoError(t, kube.Create(t.Context(), instance))
	return instance
}

// The samples of a real server reach the Portal's database, and a chart shows its traffic.
func TestSampler_ReachesThePortal(t *testing.T) {
	const password = "first-password"
	address := enginetest.StartRedis(t, "--requirepass", password)
	engine := redis.NewClient(&redis.Options{Addr: address, Password: password})
	defer func() { _ = engine.Close() }()

	restConfig, store := kubetest.StartServer(t, "api/crds"), dbtest.NewStore(t)
	require.NoError(t, v1alpha1.AddToScheme(scheme.Scheme))
	kube := kubetest.NewClient(t, restConfig, scheme.Scheme)
	createRedis(t, kube, password)

	tokenFile := filepath.Join(t.TempDir(), "token")
	createToken(t, store, createCluster(t, store), tokenFile)
	portal, _ := startPortal(t, store, "portal", "127.0.0.1:0")
	startInventory(t, restConfig, portal, tokenFile, address, false)

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		// One hit and one miss.
		require.NoError(c, engine.Set(t.Context(), "greeting", "hello", 0).Err())
		require.NoError(c, engine.Get(t.Context(), "greeting").Err())
		require.ErrorIs(c, engine.Get(t.Context(), "nothing").Err(), redis.Nil)

		minute := time.Now().Truncate(time.Minute)
		found, err := store.ListInstances(t.Context(), dbgen.ListInstancesParams{Everything: true, MaxRows: 2})
		require.NoError(c, err)
		require.Len(c, found, 1)
		buckets, err := metrics.Read(t.Context(), store.Queries, found[0].Instance.ID,
			metrics.Window{From: minute.Add(-time.Hour), To: minute.Add(time.Hour), Step: 2 * time.Hour})
		require.NoError(c, err)
		require.Len(c, buckets, 1)
		chart := buckets[0]
		require.NotNil(c, chart.HitRate)
		assert.InDelta(c, 0.5, *chart.HitRate, 0.1)
		assert.InDelta(c, 1.0, *chart.Reachable, 0)
		assert.InDelta(c, 1.0, *chart.Keys, 0)
		assert.Positive(c, *chart.UsedMemoryBytes)
		assert.Positive(c, *chart.NetInputBytesPerSec)
		assert.Positive(c, *chart.CPUCoresUsed)
		assert.Nil(c, chart.MaxReplicationLagBytes, "it has no replicas")
	}, patience, 50*time.Millisecond)
}
