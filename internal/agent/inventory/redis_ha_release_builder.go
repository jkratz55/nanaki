package inventory

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
)

// Names in the redis-ha chart, as of version 4.52.0.
const (
	portPrimary      = "tcp-haproxy"
	portReadOnly     = "tcp-haproxyreadonly"
	claimData        = "data"
	variablePassword = "AUTH"
)

// isRelease reports whether a StatefulSet was created by a release of the redis-ha chart
// itself, and not by the Controller. apps are the chart's possible names.
func isRelease(statefulSet *appsv1.StatefulSet, apps []string) bool {
	labels := statefulSet.Spec.Template.Labels
	if !slices.Contains(apps, labels[labelApp]) || labels[labelRelease] == "" {
		return false
	}
	for _, owner := range statefulSet.OwnerReferences {
		if owner.Kind == v1alpha1.KindRedisInstance {
			return false
		}
	}
	return true
}

func releaseName(statefulSet *appsv1.StatefulSet) string {
	return strings.TrimSuffix(statefulSet.Name, naming.RedisStatefulSet(""))
}

// buildRedisHARelease describes a release of the redis-ha chart (SPEC §11.5.3).
func buildRedisHARelease(statefulSet *appsv1.StatefulSet, around surroundings) *agentpb.Instance {
	name := releaseName(statefulSet)
	instance := newInstance(agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, name, statefulSet)
	instance.ObservedGeneration = statefulSet.Status.ObservedGeneration
	instance.DesiredReplicas = 1 // the default of Kubernetes
	if statefulSet.Spec.Replicas != nil {
		instance.DesiredReplicas = *statefulSet.Spec.Replicas
	}
	for _, claim := range statefulSet.Spec.VolumeClaimTemplates {
		if claim.Name == claimData {
			instance.StorageBytes = claim.Spec.Resources.Requests.Storage().Value()
		}
	}
	instance.Credentials = &agentpb.CredentialsInfo{}
	if redis := findContainer(statefulSet.Spec.Template.Spec.Containers, containerRedis); redis != nil {
		instance.Version, instance.Image = imageTag(redis.Image), redis.Image
		instance.MemoryBytes, instance.CpuMillis = memory(redis.Resources.Limits), milliCPU(redis.Resources.Requests)
		if source := passwordSource(redis); source != nil {
			instance.Credentials = &agentpb.CredentialsInfo{AuthEnabled: true, SecretName: source.Name, SecretKey: source.Key}
		}
	}

	labels := statefulSet.Spec.Template.Labels
	engine := around.podsWhere(statefulSet.Namespace, func(pod *corev1.Pod) bool { return isOwnedBy(pod, statefulSet) })
	proxies := around.podsWhere(statefulSet.Namespace, hasLabels(map[string]string{
		labelApp: labels[labelApp] + proxyAppSuffix, labelRelease: labels[labelRelease],
	}))
	instance.Pods = newEnginePods(engine, containerRedis, statefulSet.Status.UpdateRevision)
	roles := around.roles[keyOf(instance.Ref)]
	for _, pod := range instance.Pods {
		pod.Role = roles.ByPod[access.Pod{Name: pod.GetName(), IP: pod.GetIp()}]
	}
	instance.ReadyReplicas = countReady(instance.Pods)
	instance.Endpoints = releaseEndpoints(types.NamespacedName{Namespace: statefulSet.Namespace, Name: name}, around)
	proxyPods := newProxyPods(proxies)
	state := releaseState{
		isDeleted: !statefulSet.DeletionTimestamp.IsZero(), isStarting: around.isStarting(instance.Ref, statefulSet), roles: roles,
		lacksProxy: instance.Endpoints.GetPrimaryHost() != "" && countReady(proxyPods) == 0,
	}
	instance.Phase, instance.Message = releasePhase(instance, state)
	instance.Pods = append(instance.Pods, proxyPods...)
	instance.Message = withScheduling(instance.Message, append(engine, proxies...))
	instance.Rollout = &agentpb.RolloutInfo{}
	return instance
}

// passwordSource returns where a container has its password from, or nil if it has none.
func passwordSource(container *corev1.Container) *corev1.SecretKeySelector {
	for _, variable := range container.Env {
		if variable.Name == variablePassword && variable.ValueFrom != nil {
			return variable.ValueFrom.SecretKeyRef
		}
	}
	return nil
}

// releaseState is what the phase of a release depends on, besides its engine pods.
type releaseState struct {
	isDeleted, isStarting bool
	lacksProxy            bool // clients are to connect to HAProxy, but none of its pods is ready
	roles                 access.Roles
}

// releasePhase works out how a release is doing. instance has its engine pods only. That
// the pods could not be asked for their roles is not held against them, since the reason
// may be the network or a configuration that the Agent does not support.
func releasePhase(instance *agentpb.Instance, state releaseState) (phase agentpb.Phase, message string) {
	outdated := 0
	for _, pod := range instance.GetPods() {
		if !pod.GetUpToDate() {
			outdated++
		}
	}
	ready, desired := instance.GetReadyReplicas(), instance.GetDesiredReplicas()
	progress := fmt.Sprintf("%d/%d pods ready", ready, desired)
	isComplete := ready >= desired && (state.roles.Master != nil || len(state.roles.ByPod) == 0)
	switch {
	case state.isDeleted:
		return agentpb.Phase_PHASE_TERMINATING, ""
	case outdated > 0 || instance.GetGeneration() != instance.GetObservedGeneration():
		return agentpb.Phase_PHASE_UPDATING, fmt.Sprintf("%d/%d pods up to date", len(instance.GetPods())-outdated, desired)
	case desired == 0:
		return agentpb.Phase_PHASE_DEGRADED, "it is scaled down to no pods at all"
	case isComplete && !state.lacksProxy:
		return agentpb.Phase_PHASE_READY, ""
	case state.isStarting:
		return agentpb.Phase_PHASE_PROVISIONING, progress
	case isComplete:
		return agentpb.Phase_PHASE_DEGRADED, "no HAProxy pod is ready, so clients cannot connect"
	case ready >= desired:
		return agentpb.Phase_PHASE_DEGRADED, "the pods do not agree on a master"
	default:
		return agentpb.Phase_PHASE_DEGRADED, progress
	}
}

func releaseEndpoints(release types.NamespacedName, around surroundings) *agentpb.Endpoints {
	endpoints := &agentpb.Endpoints{
		SentinelHost: naming.ServiceHost(naming.RedisHeadlessService(release.Name), release.Namespace, around.clusterDomain),
		SentinelPort: naming.PortSentinel, SentinelMasterGroup: around.details.masterGroup(release),
	}
	proxy := around.services[types.NamespacedName{Namespace: release.Namespace, Name: naming.RedisProxy(release.Name)}]
	if proxy == nil {
		return endpoints
	}
	host := naming.ServiceHost(proxy.Name, proxy.Namespace, around.clusterDomain)
	endpoints.PrimaryHost, endpoints.PrimaryPort = host, cmp.Or(servicePort(proxy, portPrimary), servicePortNumber(proxy, naming.PortPrimary))
	if port := cmp.Or(servicePort(proxy, portReadOnly), servicePortNumber(proxy, naming.PortReadOnly)); port != 0 {
		endpoints.ReadOnlyHost, endpoints.ReadOnlyPort = host, port
	}
	return endpoints
}

// servicePort returns the number of the port with the name, or 0.
func servicePort(service *corev1.Service, name string) int32 {
	for _, port := range service.Spec.Ports {
		if port.Name == name {
			return port.Port
		}
	}
	return 0
}

// servicePortNumber returns number if the Service has such a port, or 0.
func servicePortNumber(service *corev1.Service, number int32) int32 {
	for _, port := range service.Spec.Ports {
		if port.Port == number {
			return number
		}
	}
	return 0
}
