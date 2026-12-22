package inventory

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
)

func newRedisInstance() *v1alpha1.RedisInstance {
	return &v1alpha1.RedisInstance{
		ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "a", UID: "u", Generation: 2},
		Spec: v1alpha1.RedisInstanceSpec{
			Image: "redis:8", Version: "8.2.1", Replicas: 3, TLS: &v1alpha1.TLSSpec{},
			Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("250m"), corev1.ResourceMemory: resource.MustParse("1Gi")},
				Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("2Gi")},
			},
			Persistence: v1alpha1.PersistenceSpec{Size: resource.MustParse("8Gi")},
		},
	}
}

func TestBuildRedisInstance(t *testing.T) {
	around := newSurroundings()
	key := types.NamespacedName{Namespace: "redis", Name: "a"}
	labels := func(instance, component, revision string) map[string]string {
		return map[string]string{naming.LabelInstance: instance, naming.LabelComponent: component, labelControllerRevision: revision}
	}
	stuck := newPod("a-server-2", "", labels("a", "redis", "old"))
	stuck.Status.Conditions = []corev1.PodCondition{unscheduled("no node")}
	around.pods["redis"] = []*corev1.Pod{
		newPod("a-haproxy-1", "9", labels("a", "proxy", "")), stuck, newPod("a-server-1", "2", labels("a", "redis", "new")),
		newPod("a-server-0", "1", labels("a", "redis", "new")), newPod("b-server-0", "3", labels("b", "redis", "new")),
	}
	around.statefulSets[types.NamespacedName{Namespace: "redis", Name: "a-server"}] = &appsv1.StatefulSet{
		Status: appsv1.StatefulSetStatus{UpdateRevision: "new"},
	}
	around.credentials[key] = &v1alpha1.InstanceCredential{Status: v1alpha1.InstanceCredentialStatus{PasswordVersion: 4}}
	resource := newRedisInstance()
	resource.Status = v1alpha1.RedisInstanceStatus{
		ObservedGeneration: 1, Phase: v1alpha1.PhaseUpdating, ReadyReplicas: 2, Master: &v1alpha1.MasterStatus{Pod: "a-server-1"},
		Conditions: []metav1.Condition{{Type: "Available", Message: "no"}, {Type: v1alpha1.ConditionReady, Message: "2 of 3 pods are ready"}},
		Endpoints:  &v1alpha1.EndpointsStatus{PrimaryHost: "p", PrimaryPort: 6379, ReadOnlyHost: "r", ReadOnlyPort: 6380, TLS: true},
		Rollout: &v1alpha1.RolloutStatus{
			State: v1alpha1.RolloutStalled, Step: "ReplacingPod", Message: "slow", StartedAt: metav1.Time{Time: now},
		},
	}
	instance := buildRedisInstance(resource, around)
	assert.Equal(t, agentpb.Phase_PHASE_UPDATING, instance.GetPhase())
	assert.Equal(t, "2 of 3 pods are ready: no node", instance.GetMessage())
	assert.Equal(t, []int64{2, 1}, []int64{instance.GetGeneration(), instance.GetObservedGeneration()})
	assert.Equal(t, []string{"8.2.1", "redis:8"}, []string{instance.GetVersion(), instance.GetImage()})
	assert.Equal(t, []int32{3, 2}, []int32{instance.GetDesiredReplicas(), instance.GetReadyReplicas()})
	assert.Equal(t, []int64{2 << 30, 250, 8 << 30}, []int64{instance.GetMemoryBytes(), instance.GetCpuMillis(), instance.GetStorageBytes()})
	assert.Len(t, instance.GetConditions(), 2)

	require.Len(t, instance.GetPods(), 4)
	roles, upToDate := map[string]agentpb.Role{}, map[string]bool{}
	for _, pod := range instance.GetPods() {
		roles[pod.GetName()], upToDate[pod.GetName()] = pod.GetRole(), pod.GetUpToDate()
	}
	assert.Equal(t, map[string]agentpb.Role{
		"a-server-0": agentpb.Role_ROLE_REPLICA, "a-server-1": agentpb.Role_ROLE_MASTER, "a-server-2": 0, "a-haproxy-1": 0,
	}, roles)
	assert.Equal(t, map[string]bool{"a-server-0": true, "a-server-1": true, "a-server-2": false, "a-haproxy-1": true}, upToDate)

	endpoints := instance.GetEndpoints()
	assert.Equal(t, []string{"p", "r", "", "CA of redis/a-tls"},
		[]string{endpoints.GetPrimaryHost(), endpoints.GetReadOnlyHost(), endpoints.GetSentinelHost(), endpoints.GetCaPem()})
	assert.Equal(t, []int32{6379, 6380}, []int32{endpoints.GetPrimaryPort(), endpoints.GetReadOnlyPort()})
	assert.True(t, endpoints.GetTls())
	assert.Equal(t, now, endpoints.GetCertificateNotAfter().AsTime())
	credentials := instance.GetCredentials()
	assert.True(t, credentials.GetAuthEnabled())
	assert.Equal(t, []string{"a-credentials", "password"}, []string{credentials.GetSecretName(), credentials.GetSecretKey()})
	assert.Equal(t, int64(4), credentials.GetPasswordVersion())
	rollout := instance.GetRollout()
	assert.True(t, rollout.GetInProgress())
	assert.True(t, rollout.GetStalled())
	assert.Equal(t, []string{"ReplacingPod", "slow"}, []string{rollout.GetStep(), rollout.GetMessage()})
	assert.Equal(t, now, rollout.GetStartedAt().AsTime())
}

func TestBuildRedisInstance_BeforeTheControllerHasSeenIt(t *testing.T) {
	resource := newRedisInstance()
	instance := buildRedisInstance(resource, newSurroundings())
	assert.Equal(t, agentpb.Phase_PHASE_PENDING, instance.GetPhase())
	assert.Empty(t, instance.GetPods())
	assert.True(t, instance.GetEndpoints().GetTls(), "as asked for")
	assert.False(t, instance.GetRollout().GetInProgress())
	resource.Spec.TLS = nil
	resource.Status.CredentialsSecretName = "other"
	instance = buildRedisInstance(resource, newSurroundings())
	assert.Empty(t, instance.GetEndpoints().GetCaPem())
	assert.Equal(t, "other", instance.GetCredentials().GetSecretName())
}

func TestBuildRedisInstance_Phases(t *testing.T) {
	for phase, want := range map[v1alpha1.RedisInstancePhase]agentpb.Phase{
		v1alpha1.PhasePending: agentpb.Phase_PHASE_PENDING, v1alpha1.PhaseProvisioning: agentpb.Phase_PHASE_PROVISIONING,
		v1alpha1.PhaseReady: agentpb.Phase_PHASE_READY, v1alpha1.PhaseUpdating: agentpb.Phase_PHASE_UPDATING,
		v1alpha1.PhaseDegraded: agentpb.Phase_PHASE_DEGRADED, v1alpha1.PhaseFailed: agentpb.Phase_PHASE_FAILED,
		v1alpha1.PhaseTerminating: agentpb.Phase_PHASE_TERMINATING,
	} {
		resource := newRedisInstance()
		resource.Status.Phase = phase
		assert.Equal(t, want, buildRedisInstance(resource, newSurroundings()).GetPhase(), phase)
		resource.DeletionTimestamp = &metav1.Time{Time: now}
		assert.Equal(t, agentpb.Phase_PHASE_TERMINATING, buildRedisInstance(resource, newSurroundings()).GetPhase(), phase)
	}
}
