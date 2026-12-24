package redisinstance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.uber.org/zap"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/apply"
	"github.com/jkratz55/nanaki/internal/controller/chart"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/controller/volume"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
)

// maxReplicas is the limit the CRD sets.
const maxReplicas = 7

// Reasons of the condition Reconciled that decide the phase.
const (
	reasonInvalidSpec       = "InvalidSpec"
	reasonRenderFailed      = "RenderFailed"
	reasonStaleVolumesFound = "StaleVolumesFound"
	reasonScalingDown       = "ScalingDown"
	reasonNameInUse         = "NameInUse" // by something that Nanaki does not manage
)

// halt ends converging without being a failure that trying again soon could fix.
// It is shown as the condition Reconciled.
type halt struct {
	reason     string
	message    string
	needsHuman bool          // nothing will change until someone acts
	retryAfter time.Duration // if it differs from the usual interval
}

func (h *halt) Error() string { return h.message }

// converger changes the cluster.
type converger struct {
	client       client.Client
	lookup       lookup
	builder      *chart.Builder
	applier      *apply.Applier
	certifier    *certifier
	scaler       *scaler
	expander     *volume.Expander
	config       config.ControllerConfig
	capabilities chart.Capabilities
	recorder     events.EventRecorder
	clock        clock.Clock
	logger       *zap.Logger
}

// converge brings the instance's objects into the state its spec describes. The
// steps are those of SPEC §8.4. The remark says what did not work, but does not keep the
// instance from being changed.
func (c *converger) converge(ctx context.Context, instance *v1alpha1.RedisInstance) (remark string, err error) {
	if instance.Spec.Paused {
		return "", &halt{reason: "Paused", message: "spec.paused is set; nothing is changed until it is removed"}
	}
	if err := validate(instance); err != nil {
		return "", &halt{reason: reasonInvalidSpec, message: err.Error(), needsHuman: true}
	}
	statefulSet, err := c.lookup.statefulSet(ctx, instance)
	if err != nil {
		return "", err
	}
	if err := c.requireFreeName(ctx, instance, statefulSet); err != nil {
		return "", err
	}
	credential, err := c.ensureCredential(ctx, instance)
	if err != nil {
		return "", err
	}
	certificate, remark, err := c.certifier.ensure(ctx, instance)
	if err != nil {
		return "", err
	}
	if err := c.scaler.prepare(ctx, instance, statefulSet); err != nil {
		return "", err
	}
	storage, err := c.planStorage(ctx, instance, statefulSet)
	if err != nil {
		return "", err
	}
	objects, err := c.builder.Build(ctx, chart.ValuesInput{
		Instance:             instance,
		Config:               c.config,
		CredentialsSecret:    naming.CredentialsSecret(instance.Name),
		FinalizedCredVersion: credential.Status.FinalizedVersion,
		AcceptedCredVersion:  credential.Status.AcceptedVersion,
		Certificate:          certificate,
		EffectiveStorage:     storage.size,
		VolumeResizeNudge:    storage.nudge,
		KubeVersion:          c.capabilities.KubeVersion,
		ServiceMonitors:      c.wantsServiceMonitors(),
	})
	if err != nil {
		return "", &halt{reason: reasonRenderFailed, message: err.Error(), needsHuman: true}
	}
	// Only now is it certain that there is a new one to take its place.
	if storage.mustBeReplaced {
		if err := c.expander.Release(ctx, statefulSet); err != nil {
			return "", err
		}
	}
	if err := c.applyObjects(ctx, instance, objects); err != nil {
		return "", err
	}
	if instance.Spec.TLS == nil {
		return remark, c.certifier.remove(ctx, instance)
	}
	return remark, nil
}

// refuseInUse makes a halt of the error that an object exists already, such as that of a Helm
// release of the same name. Taking it over would replace the configuration and the password
// of a server that people use, and deleting the instance would delete its data.
func refuseInUse(instance *v1alpha1.RedisInstance, err error) error {
	foreign, isForeign := errors.AsType[*apply.OwnedByOther](err)
	switch {
	case !isForeign:
		return err
	case foreign.OwnerKind == v1alpha1.KindRedisInstance && foreign.OwnerName == instance.Name:
		return &halt{reason: "WaitingForCleanUp", message: "Kubernetes is still deleting an earlier instance of this name"}
	default:
		return &halt{reason: reasonNameInUse, needsHuman: true, message: foreign.Error() +
			"; remove what uses this name, or give the instance another one"}
	}
}

// validate repeats what the API server and the Portal check. A setting becomes a
// line of redis.conf, so accepting a bad one could turn off the password.
func validate(instance *v1alpha1.RedisInstance) error {
	if err := naming.ValidateInstanceName(instance.Name); err != nil {
		return fmt.Errorf("the name %w", err)
	}
	for key, value := range instance.Spec.Config {
		if err := instancespec.CheckConfigKey(instancespec.EngineRedis, key); err != nil {
			return fmt.Errorf("config key %q: %w", key, err)
		}
		if err := instancespec.CheckConfigText(string(value)); err != nil {
			return fmt.Errorf("config value of %q: %w", key, err)
		}
	}
	return nil
}

// requireFreeName stops an instance whose StatefulSet or volumes are not its own, before
// anything is scaled, grown or applied. Applying checks the other objects.
func (c *converger) requireFreeName(ctx context.Context, instance *v1alpha1.RedisInstance, statefulSet *appsv1.StatefulSet) error {
	if statefulSet == nil {
		return c.refuseStaleVolumes(ctx, instance)
	}
	reference := apply.Reference{Group: appsv1.GroupName, Kind: "StatefulSet", Name: statefulSet.Name}
	return refuseInUse(instance, apply.RequireOwner(statefulSet, reference, instance.UID))
}

// refuseStaleVolumes stops a new instance from starting on the volumes of an
// earlier one with the same name, which may have been another team's.
func (c *converger) refuseStaleVolumes(ctx context.Context, instance *v1alpha1.RedisInstance) error {
	claims, err := c.lookup.dataVolumeClaims(ctx, instance, maxReplicas)
	if err != nil {
		return err
	}
	for _, claim := range claims {
		if isForeign(claim, instance) {
			return &halt{reason: reasonStaleVolumesFound, needsHuman: true, message: fmt.Sprintf(
				"PersistentVolumeClaim %s is older than this instance and may hold the data of an earlier one; delete it to continue", claim.Name)}
		}
	}
	return nil
}

// ensureCredential applies the instance's InstanceCredential and returns it once
// there is a password.
func (c *converger) ensureCredential(ctx context.Context, instance *v1alpha1.RedisInstance) (*v1alpha1.InstanceCredential, error) {
	desired, err := foreignapi.ToUnstructured(credentialOf(instance))
	if err != nil {
		return nil, err
	}
	if err := c.applier.Apply(ctx, []*unstructured.Unstructured{desired}); err != nil {
		return nil, refuseInUse(instance, err)
	}
	credential := &v1alpha1.InstanceCredential{}
	if err := c.client.Get(ctx, client.ObjectKeyFromObject(instance), credential); client.IgnoreNotFound(err) != nil {
		return nil, fmt.Errorf("read the InstanceCredential: %w", err)
	}
	if !reportCredential(instance, credential) {
		return nil, &halt{reason: "WaitingForCredentials", message: "the password is not available"}
	}
	return credential, nil
}

// isForeign reports whether a volume belongs to something else of the same name: an
// earlier instance, or a Helm release. An instance that has had objects before was checked
// at the time. One that was refused has never had any, so whatever there is is not its own.
func isForeign(claim corev1.PersistentVolumeClaim, instance *v1alpha1.RedisInstance) bool {
	isNew := len(instance.Status.Inventory) == 0 && instance.Status.FirstReadyAt == nil
	return isNew && (isRefused(instance) || claim.CreationTimestamp.Before(&instance.CreationTimestamp))
}

// storagePlan is what the StatefulSet should say about its volumes.
type storagePlan struct {
	size           resource.Quantity
	nudge          string // restarts the pods if that is what the volumes wait for
	mustBeReplaced bool   // the StatefulSet, as its volume size cannot be changed
}

// planStorage grows the volumes that are smaller than the spec says. If the
// cluster does not allow that, the instance goes on with what it has, since the
// size in the spec cannot be reduced again (SPEC §8.8).
func (c *converger) planStorage(ctx context.Context, instance *v1alpha1.RedisInstance, statefulSet *appsv1.StatefulSet) (storagePlan, error) {
	claims, err := c.lookup.dataVolumeClaims(ctx, instance, int(instance.Spec.Replicas))
	if err != nil {
		return storagePlan{}, err
	}
	pods, err := c.lookup.pods(ctx, instance, naming.ComponentRedis)
	if err != nil {
		return storagePlan{}, err
	}
	plan := storagePlan{size: instance.Spec.Persistence.Size}
	// During a rollout, another change would restart pods that have just restarted.
	canRestart := meta.IsStatusConditionTrue(instance.Status.Conditions, v1alpha1.ConditionRolloutComplete)
	plan.nudge = volume.ResizeNudge(statefulSet, pods, claims, plan.size, canRestart, c.clock.Now())

	err = c.expander.Grow(ctx, instance, claims)
	refusal, isRefused := errors.AsType[*volume.Refusal](err)
	if err != nil && !isRefused {
		return storagePlan{}, err
	}
	effective := volume.EffectiveSize(statefulSet)
	switch {
	case isRefused:
		c.reportRefusal(ctx, instance, refusal)
		if effective != nil {
			plan.size = *effective
		}
	case effective != nil:
		plan.mustBeReplaced = effective.Cmp(plan.size) < 0
	}
	return plan, nil
}

// reportRefusal sets the condition VolumesReady, which summarise keeps for as long
// as the volumes are too small.
func (c *converger) reportRefusal(ctx context.Context, instance *v1alpha1.RedisInstance, refusal *volume.Refusal) {
	previous := meta.FindStatusCondition(instance.Status.Conditions, v1alpha1.ConditionVolumesReady)
	isNews := previous == nil || previous.Reason != refusal.Reason
	setCondition(instance, v1alpha1.ConditionVolumesReady, metav1.ConditionFalse, refusal.Reason, refusal.Message)
	if isNews && isExpansionProblem(refusal.Reason) {
		c.recorder.Eventf(instance, nil, corev1.EventTypeWarning, "Volume"+refusal.Reason, "GrowVolumes", "%s", refusal.Message)
		logging.FromContext(ctx, c.logger).Warn("the volumes cannot grow", zap.String("reason", refusal.Message))
	}
}

func isExpansionProblem(reason string) bool {
	return reason == volume.ReasonNotSupported || reason == volume.ReasonRefused
}

func (c *converger) wantsServiceMonitors() bool {
	switch c.config.ServiceMonitors {
	case config.ServiceMonitorsEnabled:
		return true
	case config.ServiceMonitorsDisabled:
		return false
	default:
		return c.capabilities.ServiceMonitors
	}
}

// applyObjects applies the objects, then deletes those of the last time that are
// no longer wanted. The inventory only changes when everything worked. The Certificate is
// left out, because the certifier has just applied it, or knows that this is impossible now.
func (c *converger) applyObjects(ctx context.Context, instance *v1alpha1.RedisInstance, objects []*unstructured.Unstructured) error {
	owned := make([]apply.Reference, len(instance.Status.Inventory))
	for i, entry := range instance.Status.Inventory {
		owned[i] = apply.Reference(entry)
	}
	others := slices.DeleteFunc(slices.Clone(objects), func(object *unstructured.Unstructured) bool {
		return object.GetKind() == foreignapi.CertificateGVK.Kind
	})
	if err := c.applier.Apply(ctx, others, owned...); err != nil {
		return refuseInUse(instance, err)
	}
	inventory := make([]v1alpha1.InventoryEntry, len(objects))
	for i, object := range objects {
		inventory[i] = v1alpha1.InventoryEntry(apply.ReferenceTo(object))
	}
	if err := c.applier.Prune(ctx, instance.Namespace, instance.UID, obsolete(instance, inventory)); err != nil {
		return err
	}
	instance.Status.Inventory = inventory
	instance.Status.ChartVersion = c.builder.ChartVersion()
	return nil
}

// obsolete returns what is in the instance's inventory but not in the new one.
func obsolete(instance *v1alpha1.RedisInstance, inventory []v1alpha1.InventoryEntry) []apply.Reference {
	var result []apply.Reference
	for _, entry := range instance.Status.Inventory {
		if !slices.Contains(inventory, entry) && !isAnnounceService(instance.Name, entry) {
			result = append(result, apply.Reference(entry))
		}
	}
	return result
}

// isAnnounceService recognises the Services by which Redis and Sentinel know the
// pods. They must exist until the pod is gone, so scaling down removes them
// separately (SPEC §8.7.6).
func isAnnounceService(instance string, entry v1alpha1.InventoryEntry) bool {
	if entry.Kind != "Service" {
		return false
	}
	for ordinal := range maxReplicas {
		if entry.Name == naming.RedisAnnounceService(instance, ordinal) {
			return true
		}
	}
	return false
}
