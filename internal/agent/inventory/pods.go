package inventory

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	labelControllerRevision = "controller-revision-hash" // on the pods of a StatefulSet
	labelTemplateHash       = "pod-template-hash"        // on the pods of a Deployment

	// reasonUnschedulable is what Nanaki reports for a pod that fits on no node.
	reasonUnschedulable = "Unschedulable"
)

// Names of the containers that serve clients.
const (
	containerRedis     = "redis"
	containerDragonfly = "dragonfly"
	containerHAProxy   = "haproxy"
)

// newPodInfo describes a pod whose main container has the given name.
func newPodInfo(pod *corev1.Pod, component agentpb.Component, container string) *agentpb.PodInfo {
	info := &agentpb.PodInfo{
		Name: pod.Name, Component: component, Ready: isReady(pod), Phase: string(pod.Status.Phase),
		Node: pod.Spec.NodeName, Ip: pod.Status.PodIP, StartedAt: timestamp(pod.Status.StartTime), WaitingReason: waitingReason(pod),
	}
	for _, status := range pod.Status.ContainerStatuses {
		info.Restarts += status.RestartCount
	}
	if main := findContainer(pod.Spec.Containers, container); main != nil {
		info.Image = main.Image
	}
	return info
}

// newEnginePods describes the pods of a StatefulSet by ordinal. They are up to date if
// they have its newest revision, which is not known if there is no StatefulSet.
func newEnginePods(pods []*corev1.Pod, container, updateRevision string) []*agentpb.PodInfo {
	infos := make([]*agentpb.PodInfo, len(pods))
	for i, pod := range pods {
		infos[i] = newPodInfo(pod, agentpb.Component_COMPONENT_ENGINE, container)
		infos[i].UpToDate = updateRevision != "" && pod.Labels[labelControllerRevision] == updateRevision
	}
	slices.SortFunc(infos, func(a, b *agentpb.PodInfo) int {
		return cmp.Or(cmp.Compare(naming.PodOrdinal(a.GetName()), naming.PodOrdinal(b.GetName())), cmp.Compare(a.GetName(), b.GetName()))
	})
	return infos
}

// newProxyPods describes HAProxy pods by name. Those with the template of the youngest
// pod are up to date.
func newProxyPods(pods []*corev1.Pod) []*agentpb.PodInfo {
	var youngest *corev1.Pod
	for _, pod := range pods {
		if youngest == nil || youngest.CreationTimestamp.Before(&pod.CreationTimestamp) {
			youngest = pod
		}
	}
	infos := make([]*agentpb.PodInfo, len(pods))
	for i, pod := range pods {
		infos[i] = newPodInfo(pod, agentpb.Component_COMPONENT_PROXY, containerHAProxy)
		infos[i].UpToDate = pod.Labels[labelTemplateHash] == youngest.Labels[labelTemplateHash]
	}
	slices.SortFunc(infos, func(a, b *agentpb.PodInfo) int { return cmp.Compare(a.GetName(), b.GetName()) })
	return infos
}

func isReady(pod *corev1.Pod) bool {
	condition := findCondition(pod, corev1.PodReady)
	return pod.DeletionTimestamp.IsZero() && condition != nil && condition.Status == corev1.ConditionTrue
}

func findCondition(pod *corev1.Pod, kind corev1.PodConditionType) *corev1.PodCondition {
	for i := range pod.Status.Conditions {
		if pod.Status.Conditions[i].Type == kind {
			return &pod.Status.Conditions[i]
		}
	}
	return nil
}

func findContainer(containers []corev1.Container, name string) *corev1.Container {
	for i := range containers {
		if containers[i].Name == name {
			return &containers[i]
		}
	}
	return nil
}

// waitingReason returns why a pod does not run, or "". The init containers run one after
// the other before all others, which wait for no better reason than that.
func waitingReason(pod *corev1.Pod) string {
	if unschedulable(pod) != "" {
		return reasonUnschedulable
	}
	for _, status := range slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses) {
		if !status.Ready && status.State.Waiting != nil {
			return status.State.Waiting.Reason
		}
	}
	return ""
}

// unschedulable returns the scheduler's explanation for a pod that has no node, or "".
func unschedulable(pod *corev1.Pod) string {
	condition := findCondition(pod, corev1.PodScheduled)
	if condition == nil || condition.Status != corev1.ConditionFalse {
		return ""
	}
	return cmp.Or(condition.Message, condition.Reason, reasonUnschedulable)
}

// withScheduling adds to message what the scheduler says about pods without a node. It
// says the same about each of them.
func withScheduling(message string, pods []*corev1.Pod) string {
	for _, pod := range pods {
		reason := unschedulable(pod)
		switch {
		case reason == "":
		case message == "":
			return reason
		default:
			return message + ": " + reason
		}
	}
	return message
}

func countReady(pods []*agentpb.PodInfo) int32 {
	var ready int32
	for _, pod := range pods {
		if pod.GetReady() {
			ready++
		}
	}
	return ready
}

// timestamp converts a time that may be missing.
func timestamp(t *metav1.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t.Time)
}
