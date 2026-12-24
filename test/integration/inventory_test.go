package integration

import (
	"context"
	"net"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/commands"
	agentconfig "github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/agent/sampler"
	"github.com/jkratz55/nanaki/internal/agent/stream"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

// localAddress is where the servers of the tests are.
const localAddress = "127.0.0.1"

// redirect is an access.Resolver that sends connections to the pods elsewhere, because the
// test cluster runs none.
type redirect struct {
	*access.Resolver
	host         string
	port         int
	sentinelPort int
}

func (r redirect) Resolve(ctx context.Context, instance *agentpb.Instance) (access.Access, error) {
	target, err := r.Resolver.Resolve(ctx, instance)
	target.Port, target.SentinelPort = r.port, r.sentinelPort
	if r.sentinelPort != 0 {
		target.Replicas = 1 // There is one Sentinel, which would be no majority otherwise.
	}
	for i := range target.Pods {
		target.Pods[i].IP = r.host
	}
	return target, err
}

// startInventory runs an Agent that watches a cluster. It finds the servers of all
// instances at engine, which may be empty, and a Sentinel that takes it for the master.
// dragonflies says whether the cluster has the
// Dragonfly operator.
func startInventory(t *testing.T, cluster *rest.Config, address, tokenFile, engine string, dragonflies bool) (stop func()) {
	t.Helper()
	registry, settings, logger := prometheus.NewRegistry(), agentconfig.Default(), zaptest.NewLogger(t).Named("agent")
	outbox := stream.NewOutbox(registry)
	instances, err := inventory.New(settings, inventory.Dependencies{
		Kubernetes: cluster, Capabilities: inventory.Capabilities{RedisInstances: true, Dragonflies: dragonflies}, Outbox: outbox, Metrics: registry, Logger: logger,
	})
	require.NoError(t, err)
	live, err := client.New(cluster, client.Options{Scheme: inventory.NewScheme()})
	require.NoError(t, err)
	pods, err := corev1client.NewForConfig(cluster)
	require.NoError(t, err)
	servers := redirect{Resolver: access.NewResolver(live, instances.Cached(), "cluster.local")}
	if engine != "" {
		host, port, err := net.SplitHostPort(engine)
		require.NoError(t, err)
		require.Equal(t, "localhost", host)
		servers.host = localAddress // like the pods', which are compared before a flush
		servers.port, err = strconv.Atoi(port)
		require.NoError(t, err)
		_, port, err = net.SplitHostPort(enginetest.StartSentinel(t, 1)) // It names 127.0.0.1.
		require.NoError(t, err)
		servers.sentinelPort, err = strconv.Atoi(port)
		require.NoError(t, err)
	}
	samples := sampler.New(settings.Sampler, sampler.Dependencies{
		Inventory: instances, Outbox: outbox, Resolver: servers, Metrics: registry, Logger: logger,
	})
	dispatcher := commands.New(settings.Commands, commands.Dependencies{
		Inventory: instances, Outbox: outbox, Resolver: servers, Kubernetes: live, Pods: pods, Metrics: registry, Logger: logger,
	})
	portal := agentconfig.PortalConfig{Address: address, TokenFile: tokenFile}
	connection := stream.NewClient(portal, &agentpb.Hello{ClusterName: clusterName, AgentVersion: "test"}, stream.Dependencies{
		Outbox: outbox, Inventory: instances, Sampler: samples, Commands: dispatcher, Metrics: registry, Logger: logger,
	})
	stopInventory := start(t, func(ctx context.Context) { assert.NoError(t, instances.Run(ctx)) })
	<-instances.Synced()
	stopSampler := start(t, samples.Run)
	stopDispatcher := start(t, dispatcher.Run)
	stopClient := start(t, connection.Run)
	return func() {
		stopClient()
		stopDispatcher()
		stopSampler()
		stopInventory()
	}
}

// statuses returns the status of every instance the Portal knows, by name.
func statuses(t require.TestingT, ctx context.Context, store *db.Store) map[string]string { //nolint:revive // As in testify, t comes first.
	connection, err := store.Connect(ctx)
	require.NoError(t, err)
	defer func() { _ = connection.Close(ctx) }()
	rows, err := connection.Query(ctx, `SELECT namespace || '/' || name, status FROM instances ORDER BY created_at`)
	require.NoError(t, err)
	defer rows.Close()
	found := map[string]string{}
	for rows.Next() {
		var name, status string
		require.NoError(t, rows.Scan(&name, &status))
		found[name] = status
	}
	require.NoError(t, rows.Err())
	return found
}

func TestInventory_ReachesThePortal(t *testing.T) {
	restConfig, store := kubetest.StartServer(t, "api/crds"), dbtest.NewStore(t)
	require.NoError(t, v1alpha1.AddToScheme(scheme.Scheme))
	kube := kubetest.NewClient(t, restConfig, scheme.Scheme)
	for _, namespace := range []string{"redis", "legacy"} {
		require.NoError(t, kube.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}))
	}
	labels := map[string]string{"app": "redis-ha", "release": "old"}
	release := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: "legacy", Name: "old-redis-ha-server", Labels: labels},
		Spec: appsv1.StatefulSetSpec{
			Selector: &metav1.LabelSelector{MatchLabels: labels}, ServiceName: "old-redis-ha",
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "redis", Image: "redis:8.2.1"}}},
			},
		},
	}
	instance := func(name string) *v1alpha1.RedisInstance {
		return &v1alpha1.RedisInstance{
			ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: name},
			Spec: v1alpha1.RedisInstanceSpec{
				Image: "redis:8.2.1", Version: "8.2.1", Replicas: 3,
				Resources:   corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("1Gi")}},
				Persistence: v1alpha1.PersistenceSpec{Size: resource.MustParse("2Gi"), StorageClassName: "standard"},
			},
		}
	}
	first := instance("a")
	require.NoError(t, kube.Create(t.Context(), release))
	require.NoError(t, kube.Create(t.Context(), first))

	tokenFile := filepath.Join(t.TempDir(), "token")
	createToken(t, store, createCluster(t, store), tokenFile)
	address, _ := startPortal(t, store, "portal", "127.0.0.1:0")
	stopAgent := startInventory(t, restConfig, address, tokenFile, "", false)
	expect := func(want map[string]string) {
		t.Helper()
		require.EventuallyWithT(t, func(c *assert.CollectT) { assert.Equal(c, want, statuses(c, t.Context(), store)) }, patience, patience/200)
	}
	expect(map[string]string{"legacy/old-redis-ha": "updating", "redis/a": "provisioning"})

	first.Status = v1alpha1.RedisInstanceStatus{Phase: v1alpha1.PhaseReady, ObservedGeneration: first.Generation, ReadyReplicas: 3}
	require.NoError(t, kube.Status().Update(t.Context(), first))
	expect(map[string]string{"legacy/old-redis-ha": "updating", "redis/a": "ready"})
	require.NoError(t, kube.Delete(t.Context(), release, client.PropagationPolicy(metav1.DeletePropagationBackground)))
	expect(map[string]string{"legacy/old-redis-ha": "deleted", "redis/a": "ready"})

	stopAgent()
	require.NoError(t, kube.Delete(t.Context(), first))
	require.NoError(t, kube.Create(t.Context(), instance("b")))
	startInventory(t, restConfig, address, tokenFile, "", false)
	expect(map[string]string{"legacy/old-redis-ha": "deleted", "redis/a": "deleted", "redis/b": "provisioning"})
}
