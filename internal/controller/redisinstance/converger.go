package redisinstance

import (
	"context"
	"fmt"
	"slices"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/apply"
	"github.com/jkratz55/nanaki/internal/controller/chart"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/instancespec"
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
	config       config.ControllerConfig
	capabilities chart.Capabilities
}

// converge brings the instance's objects into the state its spec describes. The
// steps are those of SPEC §8.4.
func (c *converger) converge(ctx context.Context, instance *v1alpha1.RedisInstance) error {
	if instance.Spec.Paused {
		return &halt{reason: "Paused", message: "spec.paused is set; nothing is changed until it is removed"}
	}
	if err := validate(instance); err != nil {
		return &halt{reason: reasonInvalidSpec, message: err.Error(), needsHuman: true}
	}
	statefulSet, err := c.lookup.statefulSet(ctx, instance)
	if err != nil {
		return err
	}
	if statefulSet == nil {
		if err := c.refuseStaleVolumes(ctx, instance); err != nil {
			return err
		}
	}
	credential, err := c.ensureCredential(ctx, instance)
	if err != nil {
		return err
	}
	certificate, err := c.certifier.ensure(ctx, instance)
	if err != nil {
		return err
	}
	if err := c.scaler.prepare(ctx, instance, statefulSet); err != nil {
		return err
	}
	objects, err := c.builder.Build(ctx, chart.ValuesInput{
		Instance:             instance,
		Config:               c.config,
		CredentialsSecret:    naming.CredentialsSecret(instance.Name),
		FinalizedCredVersion: credential.Status.FinalizedVersion,
		AcceptedCredVersion:  credential.Status.AcceptedVersion,
		Certificate:          certificate,
		EffectiveStorage:     effectiveStorage(instance, statefulSet),
		KubeVersion:          c.capabilities.KubeVersion,
		ServiceMonitors:      c.wantsServiceMonitors(),
	})
	if err != nil {
		return &halt{reason: reasonRenderFailed, message: err.Error(), needsHuman: true}
	}
	if err := c.applyObjects(ctx, instance, objects); err != nil {
		return err
	}
	if instance.Spec.TLS == nil {
		return c.certifier.remove(ctx, instance)
	}
	return nil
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

// refuseStaleVolumes stops a new instance from starting on the volumes of an
// earlier one with the same name, which may have been another team's.
func (c *converger) refuseStaleVolumes(ctx context.Context, instance *v1alpha1.RedisInstance) error {
	claims, err := c.lookup.dataVolumeClaims(ctx, instance, maxReplicas)
	if err != nil {
		return err
	}
	for _, claim := range claims {
		if isStale(claim, instance) {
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
		return nil, err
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

// isStale reports whether a volume is left over from an earlier instance of the
// same name. An instance that has had objects before was checked at the time.
func isStale(claim corev1.PersistentVolumeClaim, instance *v1alpha1.RedisInstance) bool {
	isNew := len(instance.Status.Inventory) == 0 && instance.Status.FirstReadyAt == nil
	return isNew && claim.CreationTimestamp.Before(&instance.CreationTimestamp)
}

// effectiveStorage is the volume size to render. The size in a StatefulSet cannot
// be changed, so an existing one keeps what it has (SPEC §8.8).
func effectiveStorage(instance *v1alpha1.RedisInstance, statefulSet *appsv1.StatefulSet) resource.Quantity {
	if statefulSet != nil {
		for _, template := range statefulSet.Spec.VolumeClaimTemplates {
			if size, ok := template.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
				return size
			}
		}
	}
	return instance.Spec.Persistence.Size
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
// no longer wanted. The inventory only changes when everything worked.
func (c *converger) applyObjects(ctx context.Context, instance *v1alpha1.RedisInstance, objects []*unstructured.Unstructured) error {
	if err := c.applier.Apply(ctx, objects); err != nil {
		return err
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
