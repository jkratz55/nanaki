package redisinstance

import (
	"fmt"
	"slices"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/volume"
	"github.com/jkratz55/nanaki/internal/naming"
)

const reasonExpanding = "Expanding"

// Reasons why the condition RolloutComplete is not True.
const (
	reasonInProgress   = "InProgress"
	reasonPodsNotReady = "PodsNotReady" // It was complete before.
)

// readyConditions are the conditions Ready depends on, in the order in which
// they explain why an instance is not.
var readyConditions = []string{
	v1alpha1.ConditionReconciled, v1alpha1.ConditionCredentialsReady, v1alpha1.ConditionCertificateReady,
	v1alpha1.ConditionVolumesReady, v1alpha1.ConditionRolloutComplete, v1alpha1.ConditionAvailable,
}

// summarise completes the instance's status from what was observed. The
// conditions Reconciled and CredentialsReady were set while converging, and so was
// the reason why volumes cannot grow.
func summarise(instance *v1alpha1.RedisInstance, observed observation, now time.Time) {
	wasSettled := isSettled(instance)
	summariseCounts(instance, observed)
	summariseMaster(instance, observed, now)
	summariseEndpoints(instance, observed)
	summariseCertificate(instance, observed)
	summariseVolumes(instance, observed)
	summariseRollout(instance, observed)
	summariseAvailability(instance, observed)
	summariseReadiness(instance, observed)

	status := &instance.Status
	if meta.IsStatusConditionTrue(status.Conditions, v1alpha1.ConditionAvailable) && status.FirstAvailableAt == nil {
		status.FirstAvailableAt = new(metav1.NewTime(now))
	}
	if meta.IsStatusConditionTrue(status.Conditions, v1alpha1.ConditionReady) && status.FirstReadyAt == nil {
		status.FirstReadyAt = new(metav1.NewTime(now))
	}
	status.Phase = phase(instance, observed, wasSettled)
}

// isSettled reports whether the instance, as last seen, had all that its present spec asks
// for, or had it before something broke. What is missing after that was lost, and is not
// still to come.
func isSettled(instance *v1alpha1.RedisInstance) bool {
	ready := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReady)
	phase := instance.Status.Phase
	return ready != nil && ready.ObservedGeneration == instance.Generation &&
		(phase == v1alpha1.PhaseReady || phase == v1alpha1.PhaseDegraded)
}

func summariseCounts(instance *v1alpha1.RedisInstance, observed observation) {
	status := &instance.Status
	status.Replicas, status.ReadyReplicas, status.UpdatedReplicas, status.ProxyReadyReplicas = int32(len(observed.pods)), 0, 0, 0 //nolint:gosec // At most seven.
	for _, pod := range observed.pods {
		if isReady(pod) {
			status.ReadyReplicas++
		}
		if isUpdated(pod, observed.statefulSet) {
			status.UpdatedReplicas++
		}
	}
	if observed.proxy != nil {
		status.ProxyReadyReplicas = observed.proxy.Status.ReadyReplicas
	}
}

func summariseMaster(instance *v1alpha1.RedisInstance, observed observation, now time.Time) {
	status := &instance.Status
	if observed.roles.Master == nil {
		status.Master = nil
		return
	}
	pod := naming.RedisPod(instance.Name, observed.roles.Master.Ordinal)
	// Without a change the time stays, or every reconcile would write the status.
	if status.Master == nil || status.Master.Pod != pod {
		status.Master = &v1alpha1.MasterStatus{Pod: pod, ObservedAt: metav1.NewTime(now)}
	}
}

func summariseEndpoints(instance *v1alpha1.RedisInstance, observed observation) {
	host := naming.ServiceHost(naming.RedisProxy(instance.Name), instance.Namespace, observed.clusterDomain)
	instance.Status.Endpoints = &v1alpha1.EndpointsStatus{
		PrimaryHost: host, PrimaryPort: naming.PortPrimary,
		ReadOnlyHost: host, ReadOnlyPort: naming.PortReadOnly,
		TLS: instance.Spec.TLS != nil,
	}
}

func summariseCertificate(instance *v1alpha1.RedisInstance, observed observation) {
	set := func(status metav1.ConditionStatus, reason, message string) {
		setCondition(instance, v1alpha1.ConditionCertificateReady, status, reason, message)
	}
	isReady, message := certificateState(observed.certificate)
	switch {
	case instance.Spec.TLS == nil:
		set(metav1.ConditionTrue, "NotRequired", "")
	case !observed.hasCertManager:
		set(metav1.ConditionFalse, "CertManagerNotInstalled", certManagerMissing)
	case observed.certificateRemark != "": // There is one, but not the one that the spec asks for.
		set(metav1.ConditionFalse, "NotApplied", observed.certificateRemark)
	case isReady: // If the last renewal failed, the message says why.
		set(metav1.ConditionTrue, "Issued", message)
	case observed.certificate != nil && observed.certificate.Failure() != "":
		set(metav1.ConditionFalse, "Failed", message)
	default:
		set(metav1.ConditionFalse, "Issuing", message)
	}
}

func summariseVolumes(instance *v1alpha1.RedisInstance, observed observation) {
	set := func(status metav1.ConditionStatus, reason, message string) {
		setCondition(instance, v1alpha1.ConditionVolumesReady, status, reason, message)
	}
	reconciled := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReconciled)
	if reconciled != nil && reconciled.Reason == reasonStaleVolumesFound {
		set(metav1.ConditionFalse, reconciled.Reason, reconciled.Message)
		return
	}
	bound := 0
	for _, claim := range observed.claims {
		if claim.Status.Phase != corev1.ClaimBound {
			continue
		}
		bound++
	}
	if bound < int(instance.Spec.Replicas) {
		set(metav1.ConditionFalse, "Pending", fmt.Sprintf("%d of %d volumes are bound", bound, instance.Spec.Replicas))
		return
	}
	if message := growing(instance, observed.claims); message != "" {
		previous := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionVolumesReady)
		if previous != nil && isExpansionProblem(previous.Reason) && !isRequested(instance, observed.claims) {
			return // The converger has found out why they do not grow.
		}
		set(metav1.ConditionFalse, reasonExpanding, message)
		return
	}
	set(metav1.ConditionTrue, "Bound", "")
}

// isRequested reports whether every volume was asked to be as large as the spec
// says.
func isRequested(instance *v1alpha1.RedisInstance, claims []corev1.PersistentVolumeClaim) bool {
	return !slices.ContainsFunc(claims, func(c corev1.PersistentVolumeClaim) bool {
		return volume.Requested(c).Cmp(instance.Spec.Persistence.Size) < 0
	})
}

// growing describes the first volume that is still too small, or returns "".
func growing(instance *v1alpha1.RedisInstance, claims []corev1.PersistentVolumeClaim) string {
	size := instance.Spec.Persistence.Size
	for _, claim := range claims {
		capacity := claim.Status.Capacity.Storage()
		if capacity.Cmp(size) >= 0 {
			continue
		}
		message := fmt.Sprintf("%s has %s of %s", claim.Name, capacity.String(), size.String())
		for _, condition := range claim.Status.Conditions {
			isError := condition.Type == corev1.PersistentVolumeClaimControllerResizeError || condition.Type == corev1.PersistentVolumeClaimNodeResizeError
			if isError && condition.Status == corev1.ConditionTrue {
				message += ": " + condition.Message
			}
		}
		return message
	}
	return ""
}

// summariseRollout follows SPEC §8.7.2: a rollout is complete when that can be
// seen on the pods, not when nothing appears to be left to do. A pod that is lost
// afterwards does not begin another one.
func summariseRollout(instance *v1alpha1.RedisInstance, observed observation) {
	status := &instance.Status
	statefulSet := observed.statefulSet
	message, reason := "", reasonInProgress
	switch {
	case statefulSet == nil:
		message = "the StatefulSet does not exist yet"
	case statefulSet.Status.ObservedGeneration < statefulSet.Generation || statefulSet.Status.UpdateRevision == "":
		message = "the StatefulSet's latest change has not been processed yet"
	case status.ReadyReplicas < instance.Spec.Replicas && hasLostPods(instance):
		message, reason = fmt.Sprintf("%d of %d pods are ready", status.ReadyReplicas, instance.Spec.Replicas), reasonPodsNotReady
	case status.UpdatedReplicas < instance.Spec.Replicas:
		message = fmt.Sprintf("%d of %d pods have the current revision", status.UpdatedReplicas, instance.Spec.Replicas)
	case status.ReadyReplicas < instance.Spec.Replicas:
		message = fmt.Sprintf("%d of %d pods are ready", status.ReadyReplicas, instance.Spec.Replicas)
	case status.Replicas != instance.Spec.Replicas:
		message = "pods are still being removed"
	}
	if rollout := status.Rollout; rollout != nil {
		message = rollout.Message
		if rollout.State == v1alpha1.RolloutStalled {
			reason = "Stalled"
		}
	}
	if message != "" {
		setCondition(instance, v1alpha1.ConditionRolloutComplete, metav1.ConditionFalse, reason, message)
		return
	}
	setCondition(instance, v1alpha1.ConditionRolloutComplete, metav1.ConditionTrue, "Complete", "")

	requested := instance.Annotations[naming.AnnotationRestartRequestedAt]
	for _, pod := range observed.pods {
		if pod.Annotations[naming.AnnotationRestartedAt] != requested {
			return
		}
	}
	status.ObservedRestartRequest = requested
}

// hasLostPods reports whether the pods that are missing or not ready had been there:
// everything the present spec asks for was rolled out, and no pod is being replaced.
func hasLostPods(instance *v1alpha1.RedisInstance) bool {
	status := instance.Status
	last := meta.FindStatusCondition(status.Conditions, v1alpha1.ConditionRolloutComplete)
	return status.Rollout == nil && status.UpdatedReplicas == status.Replicas &&
		last != nil && last.ObservedGeneration == instance.Generation &&
		(last.Status == metav1.ConditionTrue || last.Reason == reasonPodsNotReady)
}

func summariseAvailability(instance *v1alpha1.RedisInstance, observed observation) {
	set := func(status metav1.ConditionStatus, reason, message string) {
		setCondition(instance, v1alpha1.ConditionAvailable, status, reason, message)
	}
	switch {
	case instance.Status.Master == nil:
		set(metav1.ConditionFalse, "NoMaster", explain("no pod is the master beyond doubt", observed.pods))
	case instance.Status.ProxyReadyReplicas == 0:
		set(metav1.ConditionFalse, "ProxyUnavailable", "no HAProxy pod is ready")
	default:
		set(metav1.ConditionTrue, "Available", "")
	}
}

func summariseReadiness(instance *v1alpha1.RedisInstance, observed observation) {
	set := func(status metav1.ConditionStatus, reason, message string) {
		setCondition(instance, v1alpha1.ConditionReady, status, reason, message)
	}
	for _, name := range readyConditions {
		condition := meta.FindStatusCondition(instance.Status.Conditions, name)
		if condition == nil {
			set(metav1.ConditionFalse, "Pending", name+" is not known yet")
			return
		}
		if condition.Status != metav1.ConditionTrue {
			set(metav1.ConditionFalse, condition.Reason, explain(condition.Message, observed.pods))
			return
		}
	}
	if wanted := observed.proxy.Spec.Replicas; wanted != nil && instance.Status.ProxyReadyReplicas < *wanted {
		set(metav1.ConditionFalse, "ProxyDegraded", fmt.Sprintf("%d of %d HAProxy pods are ready", instance.Status.ProxyReadyReplicas, *wanted))
		return
	}
	set(metav1.ConditionTrue, "Ready", "")
}

// explain adds why a pod cannot be scheduled to a message, because that is
// usually the cause of everything else. Often there are fewer nodes than pods.
func explain(message string, pods []corev1.Pod) string {
	for _, pod := range pods {
		for _, condition := range pod.Status.Conditions {
			if condition.Type != corev1.PodScheduled || condition.Status != corev1.ConditionFalse || condition.Message == "" ||
				strings.Contains(message, condition.Message) {
				continue
			}
			return fmt.Sprintf("%s; pod %s cannot be scheduled: %s", message, pod.Name, condition.Message)
		}
	}
	return message
}

// phase returns the first phase that applies, in the order of SPEC §8.13. wasSettled is
// what isSettled said before.
func phase(instance *v1alpha1.RedisInstance, observed observation, wasSettled bool) v1alpha1.RedisInstancePhase {
	conditions := instance.Status.Conditions
	isReady := meta.IsStatusConditionTrue(conditions, v1alpha1.ConditionReady)
	volumes := meta.FindStatusCondition(conditions, v1alpha1.ConditionVolumesReady)
	rollout := meta.FindStatusCondition(conditions, v1alpha1.ConditionRolloutComplete)
	switch {
	case hasFailed(instance):
		return v1alpha1.PhaseFailed
	case volumes.Reason == reasonExpanding:
		return v1alpha1.PhaseUpdating
	case observed.statefulSet == nil:
		return v1alpha1.PhasePending
	case instance.Status.FirstReadyAt == nil && !isReady:
		return v1alpha1.PhaseProvisioning
	case rollout.Reason == reasonInProgress || isScalingDown(instance) || isRollingOut(observed.proxy, wasSettled):
		return v1alpha1.PhaseUpdating
	case !isReady:
		return v1alpha1.PhaseDegraded
	default:
		return v1alpha1.PhaseReady
	}
}

func hasFailed(instance *v1alpha1.RedisInstance) bool {
	reconciled := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReconciled)
	return isRefused(instance) || reconciled != nil && reconciled.Status == metav1.ConditionFalse &&
		(reconciled.Reason == reasonInvalidSpec || reconciled.Reason == reasonRenderFailed)
}

// isRefused reports whether the instance was stopped because its name is in use: by
// volumes of an earlier one, or by something that Nanaki does not manage.
func isRefused(instance *v1alpha1.RedisInstance) bool {
	reconciled := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReconciled)
	return reconciled != nil && (reconciled.Reason == reasonStaleVolumesFound || reconciled.Reason == reasonNameInUse)
}

func isScalingDown(instance *v1alpha1.RedisInstance) bool {
	reconciled := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionReconciled)
	return reconciled != nil && reconciled.Reason == reasonScalingDown
}

// isRollingOut reports whether HAProxy pods are being replaced or added. If the instance
// was settled, a pod that is not available was lost.
func isRollingOut(deployment *appsv1.Deployment, wasSettled bool) bool {
	if deployment == nil {
		return false
	}
	status := deployment.Status
	return status.ObservedGeneration < deployment.Generation ||
		status.UpdatedReplicas != status.Replicas || !wasSettled && status.AvailableReplicas != status.Replicas
}

func isReady(pod corev1.Pod) bool {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady {
			return condition.Status == corev1.ConditionTrue && pod.DeletionTimestamp.IsZero()
		}
	}
	return false
}

func isUpdated(pod corev1.Pod, statefulSet *appsv1.StatefulSet) bool {
	return statefulSet != nil && statefulSet.Status.UpdateRevision != "" &&
		pod.Labels[appsv1.ControllerRevisionHashLabelKey] == statefulSet.Status.UpdateRevision
}

func setCondition(instance *v1alpha1.RedisInstance, name string, status metav1.ConditionStatus, reason, message string) {
	meta.SetStatusCondition(&instance.Status.Conditions, metav1.Condition{
		Type: name, Status: status, Reason: reason, Message: message, ObservedGeneration: instance.Generation,
	})
}
