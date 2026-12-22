package inventory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

// now is when the builders look at the objects.
var now = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// newPod returns a pod in namespace redis that is ready if it has an address.
func newPod(name, ip string, labels map[string]string) *corev1.Pod {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: name, Labels: labels},
		Spec: corev1.PodSpec{NodeName: "node-1", Containers: []corev1.Container{
			{Name: "sidecar", Image: "sidecar:1"}, {Name: "redis", Image: "redis:8"}, {Name: "haproxy", Image: "haproxy:3"},
			{Name: "dragonfly", Image: "dragonfly:2"},
		}},
		Status: corev1.PodStatus{PodIP: ip, Phase: corev1.PodRunning},
	}
	if ip != "" {
		pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
	}
	return pod
}

func waiting(reason string) corev1.ContainerStatus {
	return corev1.ContainerStatus{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason}}}
}

func unscheduled(message string) corev1.PodCondition {
	return corev1.PodCondition{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: "Unschedulable", Message: message}
}

func TestNewPodInfo(t *testing.T) {
	pod := newPod("a", "10.0.0.1", nil)
	pod.Status.StartTime = &metav1.Time{Time: now}
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{RestartCount: 2, Ready: true}, {RestartCount: 3, Ready: true}}
	info := newPodInfo(pod, agentpb.Component_COMPONENT_ENGINE, containerRedis)
	assert.Equal(t, []string{"a", "node-1", "10.0.0.1", "redis:8", "Running", ""},
		[]string{info.GetName(), info.GetNode(), info.GetIp(), info.GetImage(), info.GetPhase(), info.GetWaitingReason()})
	assert.Equal(t, int32(5), info.GetRestarts())
	assert.True(t, info.GetReady())
	assert.Equal(t, now, info.GetStartedAt().AsTime())
	assert.Equal(t, agentpb.Component_COMPONENT_ENGINE, info.GetComponent())

	pod.DeletionTimestamp = &metav1.Time{Time: now}
	info = newPodInfo(pod, agentpb.Component_COMPONENT_ENGINE, "unknown")
	assert.False(t, info.GetReady(), "about to go away")
	assert.Empty(t, info.GetImage())
	assert.Nil(t, newPodInfo(newPod("b", "", nil), 0, "").GetStartedAt())
}

func TestNewEnginePods(t *testing.T) {
	revision := func(value string) map[string]string { return map[string]string{labelControllerRevision: value} }
	pods := []*corev1.Pod{newPod("a-10", "1", revision("old")), newPod("a-2", "2", revision("new")), newPod("a-0", "", revision("new"))}
	infos := newEnginePods(pods, containerRedis, "new")
	assert.Equal(t, []string{"a-0", "a-2", "a-10"}, []string{infos[0].GetName(), infos[1].GetName(), infos[2].GetName()})
	assert.Equal(t, []bool{true, true, false}, []bool{infos[0].GetUpToDate(), infos[1].GetUpToDate(), infos[2].GetUpToDate()})
	assert.Equal(t, int32(2), countReady(infos))
	assert.False(t, newEnginePods([]*corev1.Pod{newPod("a-0", "", nil)}, containerRedis, "")[0].GetUpToDate(), "not known")
}

func TestNewProxyPods(t *testing.T) {
	old, recent, other := newPod("c", "1", map[string]string{labelTemplateHash: "old"}),
		newPod("b", "2", map[string]string{labelTemplateHash: "new"}), newPod("a", "3", map[string]string{labelTemplateHash: "new"})
	old.CreationTimestamp, recent.CreationTimestamp = metav1.Time{Time: now.Add(-time.Hour)}, metav1.Time{Time: now}
	other.CreationTimestamp = metav1.Time{Time: now.Add(-time.Minute)}
	infos := newProxyPods([]*corev1.Pod{old, recent, other})
	assert.Equal(t, []string{"a", "b", "c"}, []string{infos[0].GetName(), infos[1].GetName(), infos[2].GetName()})
	assert.Equal(t, []bool{true, true, false}, []bool{infos[0].GetUpToDate(), infos[1].GetUpToDate(), infos[2].GetUpToDate()})
	assert.Equal(t, "haproxy:3", infos[0].GetImage())
	assert.Equal(t, agentpb.Component_COMPONENT_PROXY, infos[0].GetComponent())
	assert.Empty(t, newProxyPods(nil))
}

func TestWaitingReason(t *testing.T) {
	for want, status := range map[string]corev1.PodStatus{
		"": {ContainerStatuses: []corev1.ContainerStatus{{Ready: true, State: waiting("x").State}, {}}},
		"ImagePullBackOff": {
			InitContainerStatuses: []corev1.ContainerStatus{{Ready: true}, waiting("ImagePullBackOff")},
			ContainerStatuses:     []corev1.ContainerStatus{waiting("PodInitializing")},
		},
		"CrashLoopBackOff": {ContainerStatuses: []corev1.ContainerStatus{{Ready: true}, waiting("CrashLoopBackOff")}},
		"Unschedulable":    {Conditions: []corev1.PodCondition{unscheduled("no node")}},
	} {
		assert.Equal(t, want, waitingReason(&corev1.Pod{Status: status}))
	}
}

func TestWithScheduling(t *testing.T) {
	fine, stuck := newPod("a", "1", nil), newPod("b", "", nil)
	fine.Status.Conditions = append(fine.Status.Conditions, corev1.PodCondition{Type: corev1.PodScheduled, Status: corev1.ConditionTrue})
	stuck.Status.Conditions = []corev1.PodCondition{unscheduled("0/3 nodes are available")}
	pods := []*corev1.Pod{fine, stuck, stuck}
	assert.Equal(t, "1/3 pods ready: 0/3 nodes are available", withScheduling("1/3 pods ready", pods))
	assert.Equal(t, "0/3 nodes are available", withScheduling("", pods))
	assert.Equal(t, "x", withScheduling("x", pods[:1]))
	stuck.Status.Conditions = []corev1.PodCondition{unscheduled("")}
	assert.Equal(t, "Unschedulable", withScheduling("", pods))
}
