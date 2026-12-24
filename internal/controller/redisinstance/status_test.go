package redisinstance

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/volume"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

var testTime = time.Date(2026, 12, 21, 15, 4, 5, 0, time.UTC)

// healthy returns an instance and an observation in which nothing is wrong.
func healthy() (*v1alpha1.RedisInstance, observation) {
	instance := redistest.NewInstance()
	setCondition(instance, v1alpha1.ConditionReconciled, metav1.ConditionTrue, "Applied", "")
	setCondition(instance, v1alpha1.ConditionCredentialsReady, metav1.ConditionTrue, "Available", "")
	observed := observation{
		clusterDomain: "cluster.local",
		statefulSet: &appsv1.StatefulSet{
			ObjectMeta: metav1.ObjectMeta{Generation: 2},
			Status:     appsv1.StatefulSetStatus{ObservedGeneration: 2, UpdateRevision: "new"},
		},
		proxy: &appsv1.Deployment{
			Spec:   appsv1.DeploymentSpec{Replicas: new(int32(3))},
			Status: appsv1.DeploymentStatus{Replicas: 3, UpdatedReplicas: 3, AvailableReplicas: 3, ReadyReplicas: 3},
		},
		roles: sentinel.View{
			Master:          &sentinel.Member{Ordinal: 1},
			MastersReported: 1,
			Servers:         map[int]redisconn.Replication{1: {Role: redisconn.RoleMaster}},
		},
	}
	for ordinal := range 3 {
		observed.pods = append(observed.pods, corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:        naming.RedisPod(instance.Name, ordinal),
				Labels:      map[string]string{appsv1.ControllerRevisionHashLabelKey: "new"},
				Annotations: map[string]string{},
			},
			Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
		})
		observed.claims = append(observed.claims, corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: naming.RedisDataVolumeClaim(instance.Name, ordinal)},
			Spec: corev1.PersistentVolumeClaimSpec{Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("2Gi")},
			}},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase:    corev1.ClaimBound,
				Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("2Gi")},
			},
		})
	}
	return instance, observed
}

func TestSummarise_Healthy(t *testing.T) {
	instance, observed := healthy()
	summarise(instance, observed, testTime)
	status := instance.Status
	assert.Equal(t, v1alpha1.PhaseReady, status.Phase)
	assert.Equal(t, "orders-cache-server-1", status.Master.Pod)
	assert.Equal(t, testTime, status.FirstReadyAt.Time)
	assert.Equal(t, testTime, status.FirstAvailableAt.Time)
	assert.Equal(t, []int32{3, 3, 3, 3}, []int32{status.Replicas, status.ReadyReplicas, status.UpdatedReplicas, status.ProxyReadyReplicas})
	assert.Equal(t, &v1alpha1.EndpointsStatus{
		PrimaryHost: "orders-cache-haproxy.redis.svc.cluster.local", PrimaryPort: 6379,
		ReadOnlyHost: "orders-cache-haproxy.redis.svc.cluster.local", ReadOnlyPort: 6380,
	}, status.Endpoints)

	// A second look must not change anything, or every reconcile would write.
	before := instance.DeepCopy()
	summarise(instance, observed, testTime.Add(time.Hour))
	assert.Equal(t, before.Status, instance.Status)
}

// With one HAProxy pod of three, clients can write already.
func TestSummarise_RemembersThatThereMayBeData(t *testing.T) {
	instance, observed := healthy()
	assert.False(t, instance.MayHoldData())
	observed.proxy.Status.AvailableReplicas, observed.proxy.Status.ReadyReplicas = 1, 1
	summarise(instance, observed, testTime)
	assert.Nil(t, instance.Status.FirstReadyAt)
	assert.True(t, instance.MayHoldData())
	observed.roles.Master = nil
	summarise(instance, observed, testTime.Add(time.Hour))
	assert.Equal(t, testTime, instance.Status.FirstAvailableAt.Time, "it does not forget")
}

func TestSummarise_NamesTheProblem(t *testing.T) {
	wasReady := func(i *v1alpha1.RedisInstance, _ *observation) { i.Status.FirstReadyAt = new(metav1.NewTime(testTime)) }
	for name, tt := range map[string]struct {
		change func(*v1alpha1.RedisInstance, *observation)
		reason string // of the condition Ready
		phase  v1alpha1.RedisInstancePhase
	}{
		"nothing exists yet": {
			change: func(_ *v1alpha1.RedisInstance, o *observation) { *o = observation{} },
			reason: "Pending", phase: v1alpha1.PhasePending,
		},
		"waiting for the password": {
			change: func(i *v1alpha1.RedisInstance, o *observation) {
				*o = observation{}
				setCondition(i, v1alpha1.ConditionReconciled, metav1.ConditionFalse, "WaitingForCredentials", "")
			},
			reason: "WaitingForCredentials", phase: v1alpha1.PhasePending,
		},
		"invalid": {
			change: func(i *v1alpha1.RedisInstance, _ *observation) {
				setCondition(i, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reasonInvalidSpec, "")
			},
			reason: reasonInvalidSpec, phase: v1alpha1.PhaseFailed,
		},
		"stale volumes": {
			change: func(i *v1alpha1.RedisInstance, o *observation) {
				*o = observation{}
				setCondition(i, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reasonStaleVolumesFound, "")
			},
			reason: reasonStaleVolumesFound, phase: v1alpha1.PhaseFailed,
		},
		"a volume is missing": {
			change: func(_ *v1alpha1.RedisInstance, o *observation) { o.claims = o.claims[:2] },
			reason: "Pending", phase: v1alpha1.PhaseProvisioning,
		},
		"a volume is too small": {
			change: func(i *v1alpha1.RedisInstance, _ *observation) { i.Spec.Persistence.Size = resource.MustParse("4Gi") },
			reason: reasonExpanding, phase: v1alpha1.PhaseUpdating,
		},
		"a volume cannot grow": {
			change: func(i *v1alpha1.RedisInstance, o *observation) {
				wasReady(i, o)
				i.Spec.Persistence.Size = resource.MustParse("4Gi")
				setCondition(i, v1alpha1.ConditionVolumesReady, metav1.ConditionFalse, volume.ReasonRefused, "exceeded quota")
			},
			reason: volume.ReasonRefused, phase: v1alpha1.PhaseDegraded,
		},
		"a volume grows after all": {
			change: func(i *v1alpha1.RedisInstance, o *observation) {
				wasReady(i, o)
				i.Spec.Persistence.Size = resource.MustParse("4Gi")
				setCondition(i, v1alpha1.ConditionVolumesReady, metav1.ConditionFalse, volume.ReasonRefused, "exceeded quota")
				for _, claim := range o.claims {
					claim.Spec.Resources.Requests[corev1.ResourceStorage] = resource.MustParse("4Gi")
				}
			},
			reason: reasonExpanding, phase: v1alpha1.PhaseUpdating,
		},
		"a change has not been processed": {
			change: func(i *v1alpha1.RedisInstance, o *observation) { wasReady(i, o); o.statefulSet.Generation = 3 },
			reason: "InProgress", phase: v1alpha1.PhaseUpdating,
		},
		"an outdated pod": {
			change: func(i *v1alpha1.RedisInstance, o *observation) {
				wasReady(i, o)
				o.pods[0].Labels[appsv1.ControllerRevisionHashLabelKey] = "old"
			},
			reason: "InProgress", phase: v1alpha1.PhaseUpdating,
		},
		"a stalled rollout": {
			change: func(i *v1alpha1.RedisInstance, o *observation) {
				wasReady(i, o)
				i.Status.Rollout = &v1alpha1.RolloutStatus{State: v1alpha1.RolloutStalled, Message: "pod 2 is not ready"}
			},
			reason: "Stalled", phase: v1alpha1.PhaseDegraded,
		},
		"scaling down": {
			change: func(i *v1alpha1.RedisInstance, o *observation) {
				wasReady(i, o)
				setCondition(i, v1alpha1.ConditionReconciled, metav1.ConditionFalse, reasonScalingDown, "")
			},
			reason: reasonScalingDown, phase: v1alpha1.PhaseUpdating,
		},
		"no master, new": {
			change: func(_ *v1alpha1.RedisInstance, o *observation) { o.roles = sentinel.View{} },
			reason: "NoMaster", phase: v1alpha1.PhaseProvisioning,
		},
		"no master, after it was ready": {
			change: func(i *v1alpha1.RedisInstance, o *observation) { wasReady(i, o); o.roles = sentinel.View{} },
			reason: "NoMaster", phase: v1alpha1.PhaseDegraded,
		},
		"no proxy": {
			change: func(i *v1alpha1.RedisInstance, o *observation) { wasReady(i, o); o.proxy.Status.ReadyReplicas = 0 },
			reason: "ProxyUnavailable", phase: v1alpha1.PhaseDegraded,
		},
		"a proxy is missing": {
			change: func(i *v1alpha1.RedisInstance, o *observation) { wasReady(i, o); o.proxy.Status.ReadyReplicas = 2 },
			reason: "ProxyDegraded", phase: v1alpha1.PhaseDegraded,
		},
	} {
		t.Run(name, func(t *testing.T) {
			instance, observed := healthy()
			tt.change(instance, &observed)
			summarise(instance, observed, testTime)
			ready := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReady)
			require.NotNil(t, ready)
			assert.Equal(t, metav1.ConditionFalse, ready.Status)
			assert.Equal(t, tt.reason, ready.Reason)
			assert.Equal(t, tt.phase, instance.Status.Phase)
		})
	}
}

// TestSummarise_LostPods is about instances that were ready with their present spec.
func TestSummarise_LostPods(t *testing.T) {
	notReady := []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionFalse}}
	for name, tt := range map[string]struct {
		change func(*v1alpha1.RedisInstance, *observation)
		reason string // of the condition Ready
		phase  v1alpha1.RedisInstancePhase
	}{
		"a pod is gone": {
			change: func(_ *v1alpha1.RedisInstance, o *observation) { o.pods = o.pods[:2] },
			reason: reasonPodsNotReady, phase: v1alpha1.PhaseDegraded,
		},
		"a pod is not ready": {
			change: func(_ *v1alpha1.RedisInstance, o *observation) { o.pods[0].Status.Conditions = notReady },
			reason: reasonPodsNotReady, phase: v1alpha1.PhaseDegraded,
		},
		"a proxy is gone": {
			change: func(_ *v1alpha1.RedisInstance, o *observation) {
				o.proxy.Status.ReadyReplicas, o.proxy.Status.AvailableReplicas = 2, 2
			},
			reason: "ProxyDegraded", phase: v1alpha1.PhaseDegraded,
		},
		"more pods are wanted": {
			change: func(i *v1alpha1.RedisInstance, o *observation) { i.Generation++; o.pods = o.pods[:2] },
			reason: reasonInProgress, phase: v1alpha1.PhaseUpdating,
		},
		"more proxies are wanted": {
			change: func(i *v1alpha1.RedisInstance, o *observation) {
				i.Generation++
				o.proxy.Status.ReadyReplicas, o.proxy.Status.AvailableReplicas = 2, 2
			},
			reason: "ProxyDegraded", phase: v1alpha1.PhaseUpdating,
		},
		"a pod is being replaced": {
			change: func(i *v1alpha1.RedisInstance, o *observation) {
				i.Status.Rollout = &v1alpha1.RolloutStatus{State: v1alpha1.RolloutInProgress, Message: "waiting for pods"}
				o.pods = o.pods[:2]
			},
			reason: reasonInProgress, phase: v1alpha1.PhaseUpdating,
		},
		"another pod is outdated": {
			change: func(_ *v1alpha1.RedisInstance, o *observation) {
				o.pods[0].Labels[appsv1.ControllerRevisionHashLabelKey] = "old"
				o.pods = o.pods[:2]
			},
			reason: reasonInProgress, phase: v1alpha1.PhaseUpdating,
		},
	} {
		t.Run(name, func(t *testing.T) {
			instance, observed := healthy()
			summarise(instance, observed, testTime)
			require.Equal(t, v1alpha1.PhaseReady, instance.Status.Phase)
			tt.change(instance, &observed)
			for range 3 { // It has to stay like that until the pod is back.
				summarise(instance, observed, testTime)
				assert.Equal(t, tt.reason, meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReady).Reason)
				assert.Equal(t, tt.phase, instance.Status.Phase)
			}
		})
	}
}

func TestSummarise_RollingProxiesDoNotMakeAnInstanceUnready(t *testing.T) {
	instance, observed := healthy()
	observed.proxy.Generation = 5
	summarise(instance, observed, testTime)
	assert.True(t, meta.IsStatusConditionTrue(instance.Status.Conditions, v1alpha1.ConditionReady))
	assert.Equal(t, v1alpha1.PhaseUpdating, instance.Status.Phase)
}

func TestSummarise_ExplainsPodsThatCannotBeScheduled(t *testing.T) {
	instance, observed := healthy()
	const reason = "0/2 nodes are available: 2 node(s) didn't match pod anti-affinity rules"
	observed.pods[2].Status.Conditions = []corev1.PodCondition{{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Message: reason}}
	observed.roles.Master = nil
	summarise(instance, observed, testTime)
	for _, name := range []string{v1alpha1.ConditionReady, v1alpha1.ConditionAvailable} {
		condition := meta.FindStatusCondition(instance.Status.Conditions, name)
		assert.Contains(t, condition.Message, "pod orders-cache-server-2 cannot be scheduled: "+reason, name)
	}
}

func TestSummarise_ExplainsWhyAVolumeDoesNotGrow(t *testing.T) {
	instance, observed := healthy()
	instance.Spec.Persistence.Size = resource.MustParse("4Gi")
	observed.claims[0].Status.Conditions = []corev1.PersistentVolumeClaimCondition{{
		Type: corev1.PersistentVolumeClaimControllerResizeError, Status: corev1.ConditionTrue, Message: "the disk is full",
	}}
	summarise(instance, observed, testTime)
	condition := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionVolumesReady)
	assert.Equal(t, "data-orders-cache-server-0 has 2Gi of 4Gi: the disk is full", condition.Message)
}

// A restart is done when the pods say so. The StatefulSet's status may still be
// from before the restart was requested.
func TestSummarise_ObservesARestartOnThePods(t *testing.T) {
	const requested = "2026-12-21T15:00:00Z"
	instance, observed := healthy()
	instance.Annotations = map[string]string{naming.AnnotationRestartRequestedAt: requested}
	for restarted := range observed.pods {
		summarise(instance, observed, testTime)
		assert.Empty(t, instance.Status.ObservedRestartRequest, fmt.Sprintf("%d of 3 pods restarted", restarted))
		observed.pods[restarted].Annotations[naming.AnnotationRestartedAt] = requested
	}
	summarise(instance, observed, testTime)
	assert.Equal(t, requested, instance.Status.ObservedRestartRequest)
}
