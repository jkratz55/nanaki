package commands

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

// eventTest is a cluster with instances, about which it records events.
type eventTest struct {
	client.Client
	events int
}

// record adds an event about an object.
func (e *eventTest) record(t *testing.T, about client.Object, reason string, change func(*corev1.Event)) {
	t.Helper()
	kind, err := e.GroupVersionKindFor(about)
	require.NoError(t, err)
	e.events++
	event := &corev1.Event{
		ObjectMeta: metav1.ObjectMeta{Namespace: about.GetNamespace(), Name: fmt.Sprintf("event-%d", e.events)},
		InvolvedObject: corev1.ObjectReference{
			APIVersion: kind.GroupVersion().String(), Kind: kind.Kind, Namespace: about.GetNamespace(), Name: about.GetName(), UID: about.GetUID(),
		},
		Type: corev1.EventTypeNormal, Reason: reason, Message: reason + " of " + about.GetName(),
		FirstTimestamp: metav1.Now(), LastTimestamp: metav1.Now(), Count: 1,
	}
	if change != nil {
		change(event)
	}
	require.NoError(t, e.Create(t.Context(), event))
}

// workload creates a StatefulSet or Deployment.
func (e *eventTest) workload(t *testing.T, object client.Object, name string) client.Object {
	t.Helper()
	labels := map[string]string{"app": name}
	template := corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "a", Image: "a"}}},
	}
	object.SetNamespace("redis")
	object.SetName(name)
	switch object := object.(type) {
	case *appsv1.StatefulSet:
		object.Spec = appsv1.StatefulSetSpec{Selector: &metav1.LabelSelector{MatchLabels: labels}, Template: template}
	case *appsv1.Deployment:
		object.Spec = appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: labels}, Template: template}
	}
	require.NoError(t, e.Create(t.Context(), object))
	return object
}

// pod creates a pod with a volume, whose owner is the last argument.
func (e *eventTest) pod(t *testing.T, name string, owner metav1.OwnerReference) (*corev1.Pod, *corev1.PersistentVolumeClaim) {
	t.Helper()
	claim := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "data-" + name},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{"storage": resource.MustParse("1Gi")}},
		},
	}
	require.NoError(t, e.Create(t.Context(), claim))
	owner.Controller = new(true)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: name, OwnerReferences: []metav1.OwnerReference{owner}},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "redis", Image: "redis"}},
			Volumes: []corev1.Volume{{Name: "data", VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: claim.Name},
			}}},
		},
	}
	require.NoError(t, e.Create(t.Context(), pod))
	return pod, claim
}

// reasons asks for the events of an instance, with only a few on each page.
func (e *eventTest) reasons(t *testing.T, instance *agentpb.Instance) (reasons []string, events []any) {
	t.Helper()
	d := &diagnoser{others: map[engine.Diagnostic]source{engine.DiagnosticEvents: eventSource{kubernetes: e.Client, pageSize: 3}}}
	data, err := diagnose(t, d, instance, engine.DiagnosticEvents, "", nil)
	require.NoError(t, err)
	events = data["events"].([]any)
	for _, event := range events {
		reasons = append(reasons, event.(map[string]any)["reason"].(string))
	}
	return reasons, events
}

func ownedBy(object client.Object, kind string) metav1.OwnerReference {
	return metav1.OwnerReference{APIVersion: "apps/v1", Kind: kind, Name: object.GetName(), UID: object.GetUID()}
}

func TestEventSource_Ask(t *testing.T) {
	e := &eventTest{Client: kubetest.Start(t, inventory.NewScheme(), "api/crds")} // There is no cert-manager.
	require.NoError(t, e.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "redis"}}))
	// Somebody else's instance, whose name begins in the same way.
	instances := map[string]*agentpb.Instance{}
	for _, name := range []string{"orders", "orders-2"} {
		resource := redistest.NewInstance()
		resource.Namespace, resource.Name = "redis", name
		require.NoError(t, e.Create(t.Context(), resource))
		statefulSet := e.workload(t, &appsv1.StatefulSet{}, naming.RedisStatefulSet(name))
		deployment := e.workload(t, &appsv1.Deployment{}, naming.RedisProxy(name))
		replicaSet := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: name + "-haproxy-abc", UID: deployment.GetUID() + "-rs"}}
		server, claim := e.pod(t, naming.RedisPod(name, 0), ownedBy(statefulSet, "StatefulSet"))
		proxy, _ := e.pod(t, name+"-haproxy-abc-x", ownedBy(replicaSet, "ReplicaSet"))
		credential := &v1alpha1.InstanceCredential{
			ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: name}, Spec: v1alpha1.InstanceCredentialSpec{Engine: "redis", InstanceName: name},
		}
		require.NoError(t, e.Create(t.Context(), credential))
		for i, object := range []client.Object{resource, statefulSet, deployment, replicaSet, server, claim, proxy, credential} {
			e.record(t, object, fmt.Sprintf("%s/%d", name, i), func(event *corev1.Event) {
				event.LastTimestamp = metav1.NewTime(time.Now().Add(-time.Duration(i) * time.Minute))
			})
		}
		instances[name] = &agentpb.Instance{
			Ref: &agentpb.InstanceRef{Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, Namespace: "redis", Name: name, Uid: string(resource.UID)},
			Pods: []*agentpb.PodInfo{
				{Name: server.Name, Component: agentpb.Component_COMPONENT_ENGINE},
				{Name: proxy.Name, Component: agentpb.Component_COMPONENT_PROXY}, {Name: "gone", Component: agentpb.Component_COMPONENT_PROXY},
			},
		}
	}
	resource := &corev1.Pod{}
	require.NoError(t, e.Get(t.Context(), client.ObjectKey{Namespace: "redis", Name: "orders-server-0"}, resource))
	e.record(t, resource, "old", func(event *corev1.Event) { event.LastTimestamp = metav1.NewTime(time.Now().Add(-61 * time.Minute)) })

	want := []string{"orders/0", "orders/1", "orders/2", "orders/3", "orders/4", "orders/5", "orders/6", "orders/7"}
	reasons, events := e.reasons(t, instances["orders"])
	assert.Equal(t, want, reasons, "the newest first, and none of the neighbour's")
	assert.Equal(t, "Pod/orders-server-0", events[4].(map[string]any)["object"])
	reasons, _ = e.reasons(t, instances["orders-2"])
	assert.Len(t, reasons, 8)
	assert.NotContains(t, reasons, "orders/0")

	for i := range maxEvents {
		e.record(t, resource, fmt.Sprint(i), nil)
	}
	reasons, _ = e.reasons(t, instances["orders"])
	assert.Len(t, reasons, maxEvents)
	assert.NotContains(t, reasons, "orders/7", "only the oldest are missing")
}

func TestRelatedObjects(t *testing.T) {
	names := func(kind agentpb.ResourceKind, labels map[string]string) (names []string) {
		instance := newTestInstance(kind)
		instance.Labels = labels
		for _, object := range relatedObjects(instance) {
			names = append(names, object.kind.Kind+"/"+object.name)
		}
		return names
	}
	release, dragonfly := agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY
	assert.Equal(t, []string{"StatefulSet/orders-server", "Deployment/orders-haproxy"}, names(release, nil))
	assert.Equal(t, []string{"StatefulSet/orders"}, names(dragonfly, nil), "a certificate of this name may be somebody else's")
	assert.Equal(t, []string{"StatefulSet/orders", "InstanceCredential/orders", "Certificate/orders-tls"},
		names(dragonfly, map[string]string{naming.LabelInstance: "orders"}))
}

func TestDescribeEvent(t *testing.T) {
	first, last := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC)
	tests := map[string]struct {
		event       corev1.Event
		count       int32
		first, last *time.Time
	}{
		"with a count": {corev1.Event{Count: 3, FirstTimestamp: metav1.NewTime(first), LastTimestamp: metav1.NewTime(last)}, 3, &first, &last},
		"once":         {corev1.Event{EventTime: metav1.NewMicroTime(first)}, 1, &first, &first},
		"with a series": {corev1.Event{
			EventTime: metav1.NewMicroTime(first), Series: &corev1.EventSeries{Count: 5, LastObservedTime: metav1.NewMicroTime(last)},
		}, 5, &first, &last},
		"without a time": {corev1.Event{}, 1, nil, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := describeEvent(&tt.event)
			assert.Equal(t, tt.count, got.Count)
			assert.Equal(t, tt.first, got.FirstSeen)
			assert.Equal(t, tt.last, got.LastSeen)
		})
	}
	assert.Equal(t, "BackOff", describeEvent(&corev1.Event{Reason: "BackOff"}).Message)
}
