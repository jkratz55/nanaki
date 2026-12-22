package inventory

import (
	"cmp"
	"fmt"
	"math"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	labelRole  = "role" // which the Dragonfly operator puts on the pods it has configured
	roleMaster = "master"

	flagThreads = "--proactor_threads="
)

// buildDragonfly describes a Dragonfly resource (SPEC §11.5.2).
func buildDragonfly(resource *foreignapi.Dragonfly, around surroundings) *agentpb.Instance {
	spec := resource.Spec
	key := types.NamespacedName{Namespace: resource.Namespace, Name: resource.Name}
	instance := newInstance(agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, resource.Name, resource)
	instance.Version, instance.Image = strings.TrimPrefix(imageTag(spec.Image), "v"), spec.Image
	instance.DesiredReplicas = spec.Replicas
	if spec.Resources != nil {
		instance.MemoryBytes, instance.CpuMillis = memory(spec.Resources.Limits), milliCPU(spec.Resources.Limits)
	}
	instance.Shards = dragonflyShards(spec)
	if spec.Snapshot != nil {
		instance.SnapshotCron = spec.Snapshot.Cron
		if claim := spec.Snapshot.PersistentVolumeClaimSpec; claim != nil {
			instance.StorageBytes = claim.Resources.Requests.Storage().Value()
		}
	}
	if spec.Tiering != nil {
		instance.Tiering = true
		if claim := spec.Tiering.PersistentVolumeClaimSpec; claim != nil {
			instance.TieringStorageBytes = claim.Resources.Requests.Storage().Value()
		}
	}

	pods := around.podsWhere(resource.Namespace, hasLabels(map[string]string{labelApp: resource.Name, labelAppName: appNameDragonfly}))
	revision, statefulSet := "", around.statefulSets[key]
	if statefulSet != nil {
		revision = statefulSet.Status.UpdateRevision
	}
	instance.Pods = newEnginePods(pods, containerDragonfly, revision)
	setDragonflyRoles(instance.Pods, pods)
	instance.ReadyReplicas = countReady(instance.Pods)
	instance.Phase, instance.Message = dragonflyPhase(dragonflyState{
		resource: resource, pods: instance.Pods, hasStatefulSet: statefulSet != nil,
		isStarting: around.isStarting(instance.Ref, resource),
	})
	instance.Message = withScheduling(instance.Message, pods)
	instance.Endpoints = dragonflyEndpoints(resource, around)
	instance.Credentials = dragonflyCredentials(resource, around.credentials[key])
	instance.Rollout = &agentpb.RolloutInfo{}
	return instance
}

// dragonflyShards returns the number of threads, for which Dragonfly by default uses the
// number of CPUs it may have.
func dragonflyShards(spec foreignapi.DragonflySpec) int32 {
	for _, argument := range spec.Args {
		if value, found := strings.CutPrefix(argument, flagThreads); found {
			if threads, err := strconv.ParseInt(value, 10, 32); err == nil {
				return int32(threads)
			}
		}
	}
	if spec.Resources == nil {
		return 0
	}
	return int32(min((milliCPU(spec.Resources.Limits)+999)/1000, math.MaxInt32)) //nolint:gosec // It fits after min.
}

func setDragonflyRoles(infos []*agentpb.PodInfo, pods []*corev1.Pod) {
	roles := map[string]string{}
	for _, pod := range pods {
		roles[pod.Name] = pod.Labels[labelRole]
	}
	for _, info := range infos {
		switch roles[info.GetName()] {
		case "":
		case roleMaster:
			info.Role = agentpb.Role_ROLE_MASTER
		default:
			info.Role = agentpb.Role_ROLE_REPLICA
		}
	}
}

// dragonflyState is what the phase of a Dragonfly instance depends on.
type dragonflyState struct {
	resource       *foreignapi.Dragonfly
	pods           []*agentpb.PodInfo
	hasStatefulSet bool
	isStarting     bool
}

// dragonflyPhase works out how an instance is doing, of which the operator says little.
func dragonflyPhase(state dragonflyState) (phase agentpb.Phase, message string) {
	desired, ready, masters, configured, outdated, failing := state.resource.Spec.Replicas, countReady(state.pods), 0, 0, 0, 0
	for _, pod := range state.pods {
		if pod.GetRole() == agentpb.Role_ROLE_MASTER {
			masters++
		}
		if pod.GetRole() != agentpb.Role_ROLE_UNSPECIFIED {
			configured++
		}
		if !pod.GetUpToDate() {
			outdated++
		}
		if cannotStart(pod) {
			failing++
		}
	}
	progress := fmt.Sprintf("%d/%d pods ready", ready, desired)
	operatorPhase := state.resource.Status.Phase
	operatorIsDone := operatorPhase == foreignapi.DragonflyPhaseReady || operatorPhase == foreignapi.DragonflyPhaseReadyLegacy
	switch {
	case !state.resource.DeletionTimestamp.IsZero():
		return agentpb.Phase_PHASE_TERMINATING, ""
	case !state.hasStatefulSet:
		return agentpb.Phase_PHASE_PENDING, "waiting for the Dragonfly operator"
	case len(state.pods) > 0 && failing == len(state.pods):
		return agentpb.Phase_PHASE_FAILED, "no pod can start: " + state.pods[0].GetWaitingReason()
	case outdated > 0 || operatorPhase == foreignapi.DragonflyPhaseRollingUpdate:
		return agentpb.Phase_PHASE_UPDATING, fmt.Sprintf("%d/%d pods up to date", len(state.pods)-outdated, desired)
	case ready == desired && masters == 1 && operatorIsDone:
		return agentpb.Phase_PHASE_READY, ""
	case state.isStarting || ready == 0 && configured == 0:
		return agentpb.Phase_PHASE_PROVISIONING, progress
	case ready != desired:
		return agentpb.Phase_PHASE_DEGRADED, progress
	case masters == 0:
		return agentpb.Phase_PHASE_DEGRADED, "no master elected"
	case masters > 1:
		return agentpb.Phase_PHASE_DEGRADED, fmt.Sprintf("%d pods are marked as master", masters)
	default:
		return agentpb.Phase_PHASE_DEGRADED, "the Dragonfly operator reports the phase " + strconv.Quote(operatorPhase)
	}
}

// cannotStart reports whether Kubernetes keeps failing to start a pod. ErrImagePull and
// ImagePullBackOff take turns.
func cannotStart(pod *agentpb.PodInfo) bool {
	switch pod.GetWaitingReason() {
	case "CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull":
		return true
	default:
		return false
	}
}

func dragonflyEndpoints(resource *foreignapi.Dragonfly, around surroundings) *agentpb.Endpoints {
	service := resource.Name
	if resource.Spec.ServiceSpec != nil {
		service = cmp.Or(resource.Spec.ServiceSpec.Name, service)
	}
	endpoints := &agentpb.Endpoints{
		PrimaryHost: naming.ServiceHost(service, resource.Namespace, around.clusterDomain), PrimaryPort: naming.PortPrimary,
	}
	if secret := resource.Spec.TLSSecretRef; secret != nil {
		endpoints.Tls = true
		describeCertificate(endpoints, around.details.certificate(types.NamespacedName{Namespace: resource.Namespace, Name: secret.Name}))
	}
	return endpoints
}

func dragonflyCredentials(resource *foreignapi.Dragonfly, credential *v1alpha1.InstanceCredential) *agentpb.CredentialsInfo {
	info := &agentpb.CredentialsInfo{}
	if authentication := resource.Spec.Authentication; authentication != nil && authentication.PasswordFromSecret != nil {
		info.AuthEnabled = true
		info.SecretName, info.SecretKey = authentication.PasswordFromSecret.Name, authentication.PasswordFromSecret.Key
	}
	if credential != nil && credential.Spec.Engine == string(instancespec.EngineDragonfly) {
		describeCredential(info, credential)
	}
	return info
}

// buildVanishedDragonfly describes an instance whose Dragonfly resource is gone, but whose
// InstanceCredential is still being cleaned up (SPEC §8.12). Until that is done, the name
// must not be used again. last is what was known about the instance, or nil.
func buildVanishedDragonfly(credential *v1alpha1.InstanceCredential, last *agentpb.Instance) *agentpb.Instance {
	instance := newInstance(agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, credential.Name, credential)
	instance.Ref.Uid = "" // It is not the credential's.
	if last != nil {
		instance = proto.CloneOf(last)
	}
	instance.Phase, instance.Message = agentpb.Phase_PHASE_TERMINATING, "removing the password"
	instance.Pods, instance.ReadyReplicas = nil, 0
	return instance
}

// isCleaningUp reports whether the credential is all that is left of a Dragonfly instance.
// One that is not being deleted belongs to an instance that is about to be created.
func isCleaningUp(credential *v1alpha1.InstanceCredential) bool {
	return credential.Spec.Engine == string(instancespec.EngineDragonfly) && !credential.DeletionTimestamp.IsZero()
}
