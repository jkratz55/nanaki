package inventory

import (
	"testing"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/foreignapi"
)

func newClaim(size string) *corev1.PersistentVolumeClaimSpec {
	return &corev1.PersistentVolumeClaimSpec{Resources: corev1.VolumeResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse(size)},
	}}
}

func TestBuildDragonfly(t *testing.T) {
	around, key := newSurroundings(), types.NamespacedName{Namespace: "redis", Name: "a"}
	labels := func(app, role string) map[string]string {
		return map[string]string{"app": app, "app.kubernetes.io/name": "dragonfly", "role": role, labelControllerRevision: "r"}
	}
	around.pods["redis"] = []*corev1.Pod{
		newPod("a-1", "2", labels("a", "master")), newPod("a-0", "1", labels("a", "replica")), newPod("b-0", "3", labels("b", "master")),
		newPod("other", "4", map[string]string{"app": "a"}),
	}
	around.statefulSets[key] = &appsv1.StatefulSet{Status: appsv1.StatefulSetStatus{UpdateRevision: "r"}}
	around.credentials[key] = newDragonflyCredential(false)
	resource := &foreignapi.Dragonfly{
		ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "a", UID: "u"},
		Spec: foreignapi.DragonflySpec{
			Image: "example.com:5000/dragonfly:v2.2.1", Replicas: 2, Args: []string{"--x=1", "--proactor_threads=3"},
			Resources: &corev1.ResourceRequirements{Limits: corev1.ResourceList{
				corev1.ResourceCPU: resource.MustParse("4"), corev1.ResourceMemory: resource.MustParse("1Gi"),
			}},
			Authentication: &foreignapi.DragonflyAuthentication{PasswordFromSecret: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "s"}, Key: "k",
			}},
			TLSSecretRef: &corev1.SecretReference{Name: "a-tls"},
			Snapshot:     &foreignapi.DragonflySnapshot{Cron: "0 * * * *", PersistentVolumeClaimSpec: newClaim("16Gi")},
			Tiering:      &foreignapi.DragonflyTiering{PersistentVolumeClaimSpec: newClaim("32Gi")},
		},
		Status: foreignapi.DragonflyStatus{Phase: "Ready"},
	}
	instance := buildDragonfly(resource, around)
	assert.Equal(t, agentpb.Phase_PHASE_READY, instance.GetPhase(), instance.GetMessage())
	assert.Equal(t, "2.2.1", instance.GetVersion())
	assert.Equal(t, []int32{2, 2, 3}, []int32{instance.GetDesiredReplicas(), instance.GetReadyReplicas(), instance.GetShards()})
	assert.Equal(t, []int64{1 << 30, 4000, 16 << 30, 32 << 30},
		[]int64{instance.GetMemoryBytes(), instance.GetCpuMillis(), instance.GetStorageBytes(), instance.GetTieringStorageBytes()})
	assert.Equal(t, "0 * * * *", instance.GetSnapshotCron())
	assert.True(t, instance.GetTiering())
	assert.Len(t, instance.GetPods(), 2)
	assert.Equal(t, []agentpb.Role{agentpb.Role_ROLE_REPLICA, agentpb.Role_ROLE_MASTER},
		[]agentpb.Role{instance.GetPods()[0].GetRole(), instance.GetPods()[1].GetRole()})
	endpoints := instance.GetEndpoints()
	assert.Equal(t, []string{"a.redis.svc.cluster.local", "", "CA of redis/a-tls"},
		[]string{endpoints.GetPrimaryHost(), endpoints.GetReadOnlyHost(), endpoints.GetCaPem()})
	assert.Equal(t, int32(6379), endpoints.GetPrimaryPort())
	assert.True(t, endpoints.GetTls())
	credentials := instance.GetCredentials()
	assert.True(t, credentials.GetAuthEnabled())
	assert.Equal(t, []string{"s", "k"}, []string{credentials.GetSecretName(), credentials.GetSecretKey()})
	assert.Equal(t, int64(5), credentials.GetPasswordVersion())

	around.credentials[key].Spec.Engine = "redis"
	resource.Spec = foreignapi.DragonflySpec{Replicas: 2, ServiceSpec: &foreignapi.DragonflyServiceSpec{Name: "svc"}}
	instance = buildDragonfly(resource, around)
	assert.Equal(t, "svc.redis.svc.cluster.local", instance.GetEndpoints().GetPrimaryHost())
	assert.False(t, instance.GetEndpoints().GetTls())
	assert.False(t, instance.GetCredentials().GetAuthEnabled())
	assert.Zero(t, instance.GetCredentials().GetPasswordVersion(), "that of a Redis instance")
	assert.Zero(t, instance.GetShards())
	assert.False(t, instance.GetTiering())
}

func TestDragonflyShards(t *testing.T) {
	spec := func(cpu string, args ...string) foreignapi.DragonflySpec {
		return foreignapi.DragonflySpec{Args: args, Resources: &corev1.ResourceRequirements{
			Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu)},
		}}
	}
	assert.Equal(t, int32(2), dragonflyShards(spec("1500m")))
	assert.Equal(t, int32(2), dragonflyShards(spec("2")))
	assert.Equal(t, int32(5), dragonflyShards(spec("2", "--proactor_threads=5")))
	assert.Equal(t, int32(2), dragonflyShards(spec("2", "--proactor_threads=many")))
}

func TestDragonflyPhase(t *testing.T) {
	pod := func(role agentpb.Role, ready bool) *agentpb.PodInfo {
		return &agentpb.PodInfo{Role: role, Ready: ready, UpToDate: true}
	}
	master, replica, blank := pod(agentpb.Role_ROLE_MASTER, true), pod(agentpb.Role_ROLE_REPLICA, true), pod(0, false)
	away := pod(agentpb.Role_ROLE_REPLICA, false)
	outdated := &agentpb.PodInfo{Role: agentpb.Role_ROLE_REPLICA, Ready: true}
	crashing := func(reason string) *agentpb.PodInfo { return &agentpb.PodInfo{UpToDate: true, WaitingReason: reason} }
	for name, test := range map[string]struct {
		pods     []*agentpb.PodInfo
		operator string
		young    bool
		want     agentpb.Phase
		message  string
	}{
		"ready":                {[]*agentpb.PodInfo{master, replica}, "Ready", false, agentpb.Phase_PHASE_READY, ""},
		"ready, old operator":  {[]*agentpb.PodInfo{master, replica}, "ready", false, agentpb.Phase_PHASE_READY, ""},
		"young":                {[]*agentpb.PodInfo{master, away}, "Ready", true, agentpb.Phase_PHASE_PROVISIONING, "1/2 pods ready"},
		"being set up":         {[]*agentpb.PodInfo{blank, blank}, "ResourcesCreated", false, agentpb.Phase_PHASE_PROVISIONING, "0/2 pods ready"},
		"no pods yet":          {nil, "ResourcesCreated", false, agentpb.Phase_PHASE_PROVISIONING, "0/2 pods ready"},
		"one pod is away":      {[]*agentpb.PodInfo{master, away}, "Ready", false, agentpb.Phase_PHASE_DEGRADED, "1/2 pods ready"},
		"all pods are away":    {[]*agentpb.PodInfo{away, away}, "Ready", false, agentpb.Phase_PHASE_DEGRADED, "0/2 pods ready"},
		"no master":            {[]*agentpb.PodInfo{replica, replica}, "Ready", false, agentpb.Phase_PHASE_DEGRADED, "no master elected"},
		"two masters":          {[]*agentpb.PodInfo{master, master}, "Ready", false, agentpb.Phase_PHASE_DEGRADED, "2 pods are marked as master"},
		"configuring":          {[]*agentpb.PodInfo{master, replica}, "Configuring", false, agentpb.Phase_PHASE_DEGRADED, `the Dragonfly operator reports the phase "Configuring"`},
		"outdated pod":         {[]*agentpb.PodInfo{master, outdated}, "Ready", true, agentpb.Phase_PHASE_UPDATING, "1/2 pods up to date"},
		"rolling update":       {[]*agentpb.PodInfo{master, replica}, "RollingUpdate", false, agentpb.Phase_PHASE_UPDATING, "2/2 pods up to date"},
		"nothing starts":       {[]*agentpb.PodInfo{crashing("ErrImagePull"), crashing("ImagePullBackOff")}, "", true, agentpb.Phase_PHASE_FAILED, "no pod can start: ErrImagePull"},
		"one does not start":   {[]*agentpb.PodInfo{master, crashing("CrashLoopBackOff")}, "Ready", false, agentpb.Phase_PHASE_DEGRADED, "1/2 pods ready"},
		"crashed, but waiting": {[]*agentpb.PodInfo{crashing("Unschedulable")}, "", true, agentpb.Phase_PHASE_PROVISIONING, "0/2 pods ready"},
	} {
		state := dragonflyState{resource: &foreignapi.Dragonfly{}, pods: test.pods, hasStatefulSet: true, isStarting: test.young}
		state.resource.Spec.Replicas, state.resource.Status.Phase = 2, test.operator
		phase, message := dragonflyPhase(state)
		assert.Equal(t, test.want, phase, name)
		assert.Equal(t, test.message, message, name)

		state.hasStatefulSet = false
		phase, _ = dragonflyPhase(state)
		assert.Equal(t, agentpb.Phase_PHASE_PENDING, phase, name)
		state.resource.DeletionTimestamp = &metav1.Time{Time: now}
		phase, _ = dragonflyPhase(state)
		assert.Equal(t, agentpb.Phase_PHASE_TERMINATING, phase, name)
	}
}

// newDragonflyCredential returns that of the instance a.
func newDragonflyCredential(isDeleted bool) *v1alpha1.InstanceCredential {
	credential := &v1alpha1.InstanceCredential{
		ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "a", UID: "credential"},
		Spec:       v1alpha1.InstanceCredentialSpec{Engine: "dragonfly", InstanceName: "a"},
		Status:     v1alpha1.InstanceCredentialStatus{PasswordVersion: 5},
	}
	if isDeleted {
		credential.DeletionTimestamp = &metav1.Time{Time: now}
	}
	return credential
}

func TestBuildVanishedDragonfly(t *testing.T) {
	last := &agentpb.Instance{
		Ref: &agentpb.InstanceRef{Name: "a", Uid: "u"}, Phase: agentpb.Phase_PHASE_READY, Version: "2", ReadyReplicas: 1,
		Pods: []*agentpb.PodInfo{{Name: "a-0"}},
	}
	instance := buildVanishedDragonfly(newDragonflyCredential(true), last)
	assert.Equal(t, agentpb.Phase_PHASE_TERMINATING, instance.GetPhase())
	assert.Equal(t, []string{"u", "2"}, []string{instance.GetRef().GetUid(), instance.GetVersion()})
	assert.Empty(t, instance.GetPods())
	assert.Zero(t, instance.GetReadyReplicas())
	assert.Equal(t, agentpb.Phase_PHASE_READY, last.GetPhase(), "the last message is not changed")

	instance = buildVanishedDragonfly(newDragonflyCredential(true), nil)
	assert.Equal(t, agentpb.Phase_PHASE_TERMINATING, instance.GetPhase())
	assert.Equal(t, []string{"redis", "a", ""},
		[]string{instance.GetRef().GetNamespace(), instance.GetRef().GetName(), instance.GetRef().GetUid()})
}

func TestIsCleaningUp(t *testing.T) {
	assert.True(t, isCleaningUp(newDragonflyCredential(true)))
	assert.False(t, isCleaningUp(newDragonflyCredential(false)))
	redis := newDragonflyCredential(true)
	redis.Spec.Engine = "redis"
	assert.False(t, isCleaningUp(redis))
}
