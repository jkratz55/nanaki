package commands

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

const testPods = 2

// restartTest is a restart in a cluster in which the test plays the part of the operators.
type restartTest struct {
	client.Client
	ref      *agentpb.InstanceRef
	resource client.Object
	labels   map[string]string // of the pods
	progress chan string
	done     chan error
	result   map[string]any // once there is something in done
}

// begin creates a resource and asks for its restart.
func (r *restartTest) begin(t *testing.T, kind agentpb.ResourceKind, name string) {
	t.Helper()
	require.NoError(t, r.Create(t.Context(), r.resource))
	r.ref = &agentpb.InstanceRef{Kind: kind, Namespace: r.resource.GetNamespace(), Name: name, Uid: string(r.resource.GetUID())}
	r.progress, r.done = make(chan string, 100), make(chan error, 1)
	go func() {
		restarter := &restarter{kubernetes: r.Client, interval: 20 * time.Millisecond}
		var err error
		var output output
		output, err = restarter.execute(t.Context(), work{
			command: &agentpb.Command{Target: r.ref}, logger: zap.NewNop(), report: func(progress string) { r.progress <- progress },
		})
		r.result = output.content
		r.done <- err
	}()
}

// awaitMarker waits for the request and returns the marker, which read finds in the resource.
func (r *restartTest) awaitMarker(t *testing.T, read func() string) (marker string) {
	t.Helper()
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		require.NoError(c, r.Get(t.Context(), client.ObjectKeyFromObject(r.resource), r.resource))
		marker = read()
		assert.NotEmpty(c, marker)
	}, 10*time.Second, 10*time.Millisecond)
	at, err := time.Parse(time.RFC3339, marker)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), at, time.Minute)
	return marker
}

// addPod creates a pod with the marker.
func (r *restartTest) addPod(t *testing.T, name, annotation, marker string, isReady bool) *corev1.Pod {
	t.Helper()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: r.resource.GetNamespace(), Name: name, Labels: r.labels, Annotations: map[string]string{annotation: marker},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "redis", Image: "redis"}}},
	}
	require.NoError(t, r.Create(t.Context(), pod))
	pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionFalse}}
	if isReady {
		pod.Status.Conditions[0].Status = corev1.ConditionTrue
	}
	require.NoError(t, r.Status().Update(t.Context(), pod))
	return pod
}

func (r *restartTest) expectProgress(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-r.progress:
		require.Equal(t, want, got)
	case <-time.After(10 * time.Second):
		require.Fail(t, "no progress", "expected %q", want)
	}
}

// expectWaiting makes sure that the restart is not taken for complete.
func (r *restartTest) expectWaiting(t *testing.T) {
	t.Helper()
	select {
	case err := <-r.done:
		require.Fail(t, "the command has ended too early", "%v", err)
	case <-time.After(200 * time.Millisecond):
	}
}

func (r *restartTest) expectEnd(t *testing.T) error {
	t.Helper()
	select {
	case err := <-r.done:
		return err
	case <-time.After(10 * time.Second):
		require.Fail(t, "the command does not end")
		return nil
	}
}

func newNamespace(t *testing.T, kubernetes client.Client) string {
	t.Helper()
	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "restart-"}}
	require.NoError(t, kubernetes.Create(t.Context(), namespace))
	return namespace.Name
}

func newRelease(namespace string) *appsv1.StatefulSet {
	labels := map[string]string{"app": "redis-ha", "release": "orders"}
	return &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "orders-redis-ha-server"},
		Spec: appsv1.StatefulSetSpec{
			Replicas: new(int32(testPods)), Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "redis", Image: "redis"}}},
			},
		},
	}
}

func TestRestarter_Execute(t *testing.T) {
	kubernetes := kubetest.Start(t, inventory.NewScheme(), "api/crds", "test/fixtures/crds")
	t.Run("redis instance", func(t *testing.T) { testRestartOfRedisInstance(t, kubernetes) })
	t.Run("dragonfly", func(t *testing.T) { testRestartOfDragonfly(t, kubernetes) })
	t.Run("release", func(t *testing.T) { testRestartOfRelease(t, kubernetes) })
	t.Run("release that Kubernetes does not restart", func(t *testing.T) { testRestartOfOddReleases(t, kubernetes) })
	t.Run("request replaced", func(t *testing.T) { testReplacedRestart(t, kubernetes) })
	t.Run("instance gone", func(t *testing.T) { testRestartOfMissingInstance(t, kubernetes) })
	t.Run("too slow", func(t *testing.T) { testSlowRestart(t, kubernetes) })
}

func testRestartOfRedisInstance(t *testing.T, kubernetes client.Client) {
	namespace := newNamespace(t, kubernetes)
	resource := redistest.NewInstance(func(i *v1alpha1.RedisInstance) { i.Namespace, i.Name, i.UID = namespace, "orders", "" })
	r := &restartTest{Client: kubernetes, resource: resource, labels: map[string]string{
		naming.LabelInstance: "orders", naming.LabelComponent: naming.ComponentRedis,
	}}
	r.begin(t, agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, "orders")
	marker := r.awaitMarker(t, func() string { return resource.Annotations["nanaki.jkratz55.github.io/restart-requested-at"] })
	replicas := int(resource.Spec.Replicas)
	r.expectProgress(t, fmt.Sprintf("0/%d pods restarted", replicas))
	resource.Status.Rollout = &v1alpha1.RolloutStatus{State: "InProgress", Step: "ReplacingPod", StartedAt: metav1.Now(), StepStartedAt: metav1.Now()}
	require.NoError(t, r.Status().Update(t.Context(), resource))
	r.expectProgress(t, fmt.Sprintf("0/%d pods restarted: ReplacingPod", replicas))
	r.addPod(t, "orders-redis-ha-server-0", naming.AnnotationRestartedAt, marker, true)
	r.expectProgress(t, fmt.Sprintf("1/%d pods restarted: ReplacingPod", replicas))
	resource.Status.ObservedRestartRequest = "2020-01-01T00:00:00Z"
	require.NoError(t, r.Status().Update(t.Context(), resource))
	r.expectWaiting(t)

	resource.Status.ObservedRestartRequest, resource.Status.Rollout = marker, nil
	require.NoError(t, r.Status().Update(t.Context(), resource))
	require.NoError(t, r.expectEnd(t))
	assert.Equal(t, replicas, r.result["podsRestarted"])
	assert.Less(t, r.result["durationSeconds"], 30)
}

func testRestartOfDragonfly(t *testing.T, kubernetes client.Client) {
	resource := newDragonfly()
	resource.SetNamespace(newNamespace(t, kubernetes))
	resource.SetName("sessions")
	require.NoError(t, unstructured.SetNestedField(resource.Object, int64(testPods), "spec", "replicas"))
	require.NoError(t, unstructured.SetNestedField(resource.Object, "payments", "spec", "podMetadata", "annotations", "team"))
	r := &restartTest{Client: kubernetes, resource: resource, labels: map[string]string{
		"app": "sessions", "app.kubernetes.io/name": "dragonfly",
	}}
	r.begin(t, agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, "sessions")
	marker := r.awaitMarker(t, func() string {
		value, _, _ := unstructured.NestedString(resource.Object, "spec", "podMetadata", "annotations", naming.AnnotationRestartedAt)
		return value
	})
	team, _, _ := unstructured.NestedString(resource.Object, "spec", "podMetadata", "annotations", "team")
	assert.Equal(t, "payments", team, "other annotations stay")

	setPhase := func(phase string) {
		require.NoError(t, r.Get(t.Context(), client.ObjectKeyFromObject(resource), resource))
		require.NoError(t, unstructured.SetNestedField(resource.Object, phase, "status", "phase"))
		require.NoError(t, r.Status().Update(t.Context(), resource))
	}
	setPhase("Ready") // The operator has not noticed yet.
	r.expectProgress(t, "0/2 pods restarted")
	r.addPod(t, "sessions-0", naming.AnnotationRestartedAt, marker, true)
	r.expectProgress(t, "1/2 pods restarted")
	r.addPod(t, "sessions-1", naming.AnnotationRestartedAt, marker, false)
	r.expectWaiting(t)
	setPhase("RollingUpdate")
	pod := &corev1.Pod{}
	require.NoError(t, r.Get(t.Context(), client.ObjectKey{Namespace: resource.GetNamespace(), Name: "sessions-1"}, pod))
	pod.Status.Conditions[0].Status = corev1.ConditionTrue
	require.NoError(t, r.Status().Update(t.Context(), pod))
	r.expectProgress(t, "2/2 pods restarted")
	r.expectWaiting(t)
	setPhase("Ready")
	require.NoError(t, r.expectEnd(t))
	assert.Equal(t, testPods, r.result["podsRestarted"])
}

func testRestartOfRelease(t *testing.T, kubernetes client.Client) {
	statefulSet := newRelease(newNamespace(t, kubernetes))
	r := &restartTest{Client: kubernetes, resource: statefulSet, labels: statefulSet.Spec.Selector.MatchLabels}
	r.begin(t, agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, "orders-redis-ha")
	marker := r.awaitMarker(t, func() string { return statefulSet.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"] })
	setStatus := func(generation int64, updated, ready int32, current string) {
		require.NoError(t, r.Get(t.Context(), client.ObjectKeyFromObject(statefulSet), statefulSet))
		statefulSet.Status = appsv1.StatefulSetStatus{
			ObservedGeneration: generation, Replicas: testPods, UpdatedReplicas: updated, ReadyReplicas: ready,
			CurrentRevision: current, UpdateRevision: "new",
		}
		require.NoError(t, r.Status().Update(t.Context(), statefulSet))
	}
	r.expectProgress(t, "0/2 pods restarted")
	r.addPod(t, "not-restarted-yet", annotationKubectlRestart, "2020-01-01T00:00:00Z", true)
	leaving := r.addPod(t, "leaving", annotationKubectlRestart, marker, false)
	leaving.Finalizers = []string{"example.com/stay"}
	require.NoError(t, r.Update(t.Context(), leaving))
	require.NoError(t, r.Delete(t.Context(), leaving))
	require.NoError(t, r.Get(t.Context(), client.ObjectKeyFromObject(leaving), leaving))
	leaving.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
	require.NoError(t, r.Status().Update(t.Context(), leaving))
	r.expectWaiting(t)
	require.Empty(t, r.progress, "neither of them counts")
	setStatus(statefulSet.Generation-1, testPods, testPods, "new") // This is about the template before.
	r.addPod(t, "orders-redis-ha-server-1", annotationKubectlRestart, marker, true)
	r.expectProgress(t, "1/2 pods restarted")
	r.expectWaiting(t)
	r.addPod(t, "orders-redis-ha-server-0", annotationKubectlRestart, marker, true)
	r.expectProgress(t, "2/2 pods restarted")
	r.expectWaiting(t)
	setStatus(statefulSet.Generation, testPods, testPods, "old")
	r.expectWaiting(t)
	setStatus(statefulSet.Generation, testPods, testPods, "new")
	require.NoError(t, r.expectEnd(t))
	assert.Equal(t, testPods, r.result["podsRestarted"])
}

func testRestartOfOddReleases(t *testing.T, kubernetes client.Client) {
	strategies := map[string]appsv1.StatefulSetUpdateStrategy{
		"OnDelete": {Type: appsv1.OnDeleteStatefulSetStrategyType},
		"partition": {
			Type: appsv1.RollingUpdateStatefulSetStrategyType, RollingUpdate: &appsv1.RollingUpdateStatefulSetStrategy{Partition: new(int32(1))},
		},
	}
	for name, strategy := range strategies {
		statefulSet := newRelease(newNamespace(t, kubernetes))
		statefulSet.Spec.UpdateStrategy = strategy
		r := &restartTest{Client: kubernetes, resource: statefulSet}
		r.begin(t, agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, "orders-redis-ha")
		err := r.expectEnd(t)
		assert.Equal(t, agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, codeOf(t, err), name)
		assert.ErrorContains(t, err, name)
		require.NoError(t, r.Get(t.Context(), client.ObjectKeyFromObject(statefulSet), statefulSet))
		assert.Empty(t, statefulSet.Spec.Template.Annotations, "nothing was asked for")
	}
}

func testReplacedRestart(t *testing.T, kubernetes client.Client) {
	statefulSet := newRelease(newNamespace(t, kubernetes))
	r := &restartTest{Client: kubernetes, resource: statefulSet}
	r.begin(t, agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, "orders-redis-ha")
	r.awaitMarker(t, func() string { return statefulSet.Spec.Template.Annotations[annotationKubectlRestart] })
	delete(statefulSet.Spec.Template.Annotations, annotationKubectlRestart)
	require.NoError(t, r.Update(t.Context(), statefulSet))
	assert.ErrorContains(t, r.expectEnd(t), "changed or removed the request")
}

func testRestartOfMissingInstance(t *testing.T, kubernetes client.Client) {
	statefulSet := newRelease(newNamespace(t, kubernetes))
	require.NoError(t, kubernetes.Create(t.Context(), statefulSet))
	target := &agentpb.InstanceRef{
		Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, Namespace: statefulSet.Namespace, Name: "orders-redis-ha", Uid: "earlier",
	}
	other := work{command: &agentpb.Command{Target: target}, logger: zap.NewNop()}
	_, err := newRestarter(kubernetes).execute(t.Context(), other)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NOT_FOUND, codeOf(t, err), "a later release has the name")
	target.Name = "payments"
	_, err = newRestarter(kubernetes).execute(t.Context(), other)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NOT_FOUND, codeOf(t, err))
	require.NoError(t, kubernetes.Get(t.Context(), client.ObjectKeyFromObject(statefulSet), statefulSet))
	assert.Empty(t, statefulSet.Spec.Template.Annotations)
}

func testSlowRestart(t *testing.T, kubernetes client.Client) {
	statefulSet := newRelease(newNamespace(t, kubernetes))
	require.NoError(t, kubernetes.Create(t.Context(), statefulSet))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err := newRestarter(kubernetes).execute(ctx, work{command: &agentpb.Command{Target: &agentpb.InstanceRef{
		Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, Namespace: statefulSet.Namespace, Name: "orders-redis-ha", Uid: string(statefulSet.UID),
	}}, logger: zap.NewNop(), report: func(string) {}})
	assert.ErrorContains(t, err, "At last: 0/2 pods restarted")
}
