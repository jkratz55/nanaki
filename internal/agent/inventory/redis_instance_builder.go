package inventory

import (
	"cmp"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
)

var redisInstancePhases = map[v1alpha1.RedisInstancePhase]agentpb.Phase{
	"":                         agentpb.Phase_PHASE_PENDING, // The Controller has not seen it yet.
	v1alpha1.PhasePending:      agentpb.Phase_PHASE_PENDING,
	v1alpha1.PhaseProvisioning: agentpb.Phase_PHASE_PROVISIONING,
	v1alpha1.PhaseReady:        agentpb.Phase_PHASE_READY,
	v1alpha1.PhaseUpdating:     agentpb.Phase_PHASE_UPDATING,
	v1alpha1.PhaseDegraded:     agentpb.Phase_PHASE_DEGRADED,
	v1alpha1.PhaseFailed:       agentpb.Phase_PHASE_FAILED,
	v1alpha1.PhaseTerminating:  agentpb.Phase_PHASE_TERMINATING,
}

// buildRedisInstance describes a RedisInstance (SPEC §11.5.1). The Controller has worked
// out most of it already.
func buildRedisInstance(resource *v1alpha1.RedisInstance, around surroundings) *agentpb.Instance {
	spec, status := resource.Spec, resource.Status
	key := types.NamespacedName{Namespace: resource.Namespace, Name: resource.Name}
	instance := newInstance(agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, resource.Name, resource)
	instance.ObservedGeneration = status.ObservedGeneration
	instance.Phase = redisInstancePhases[status.Phase]
	if !resource.DeletionTimestamp.IsZero() {
		instance.Phase = agentpb.Phase_PHASE_TERMINATING
	}
	instance.Conditions = newConditions(status.Conditions)
	instance.Version, instance.Image = spec.Version, spec.Image
	instance.DesiredReplicas, instance.ReadyReplicas = spec.Replicas, status.ReadyReplicas
	instance.MemoryBytes, instance.CpuMillis = memory(spec.Resources.Limits), milliCPU(spec.Resources.Requests)
	instance.StorageBytes = spec.Persistence.Size.Value()

	pods := func(component string) []*corev1.Pod {
		return around.podsWhere(resource.Namespace, hasLabels(map[string]string{
			naming.LabelInstance: resource.Name, naming.LabelComponent: component,
		}))
	}
	engine, proxies := pods(naming.ComponentRedis), pods(naming.ComponentProxy)
	revision := ""
	if statefulSet := around.statefulSets[types.NamespacedName{Namespace: key.Namespace, Name: naming.RedisStatefulSet(key.Name)}]; statefulSet != nil {
		revision = statefulSet.Status.UpdateRevision
	}
	instance.Pods = newEnginePods(engine, containerRedis, revision)
	setRoles(instance.Pods, status.Master)
	instance.Pods = append(instance.Pods, newProxyPods(proxies)...)
	for _, condition := range status.Conditions {
		if condition.Type == v1alpha1.ConditionReady {
			instance.Message = condition.Message
		}
	}
	instance.Message = withScheduling(instance.Message, append(engine, proxies...))

	instance.Endpoints = redisInstanceEndpoints(resource, around)
	instance.Credentials = &agentpb.CredentialsInfo{
		AuthEnabled: true, SecretName: cmp.Or(status.CredentialsSecretName, naming.CredentialsSecret(resource.Name)),
		SecretKey: v1alpha1.SecretKeyPassword,
	}
	describeCredential(instance.Credentials, around.credentials[key])
	instance.Rollout = newRollout(status.Rollout)
	return instance
}

// setRoles marks the master and, if there is one, takes the other pods that are ready for
// its replicas.
func setRoles(pods []*agentpb.PodInfo, master *v1alpha1.MasterStatus) {
	if master == nil {
		return
	}
	for _, pod := range pods {
		switch {
		case pod.GetName() == master.Pod:
			pod.Role = agentpb.Role_ROLE_MASTER
		case pod.GetReady():
			pod.Role = agentpb.Role_ROLE_REPLICA
		}
	}
}

func redisInstanceEndpoints(resource *v1alpha1.RedisInstance, around surroundings) *agentpb.Endpoints {
	endpoints := &agentpb.Endpoints{Tls: resource.Spec.TLS != nil}
	if status := resource.Status.Endpoints; status != nil {
		endpoints.PrimaryHost, endpoints.PrimaryPort = status.PrimaryHost, status.PrimaryPort
		endpoints.ReadOnlyHost, endpoints.ReadOnlyPort = status.ReadOnlyHost, status.ReadOnlyPort
		endpoints.Tls = status.TLS
	}
	if endpoints.GetTls() {
		secret := types.NamespacedName{Namespace: resource.Namespace, Name: naming.CertificateSecret(resource.Name)}
		describeCertificate(endpoints, around.details.certificate(secret))
	}
	return endpoints
}

func describeCertificate(endpoints *agentpb.Endpoints, details certificateDetails) {
	endpoints.CaPem, endpoints.CertificateNotAfter = details.caPEM, timestamp(details.notAfter)
}

func newRollout(rollout *v1alpha1.RolloutStatus) *agentpb.RolloutInfo {
	if rollout == nil {
		return &agentpb.RolloutInfo{}
	}
	return &agentpb.RolloutInfo{
		InProgress: true, Stalled: rollout.State == v1alpha1.RolloutStalled, Step: rollout.Step, Message: rollout.Message,
		StartedAt: timestamp(&rollout.StartedAt),
	}
}
