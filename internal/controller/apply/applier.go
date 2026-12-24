package apply

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// kindOrder is the order in which objects are applied: what pods need comes
// before the pods. Kinds not listed come last.
var kindOrder = []string{
	"Certificate", "ServiceAccount", "ConfigMap", "Secret", "Service", "NetworkPolicy", "PodDisruptionBudget",
	"StatefulSet", "Deployment", "ServiceMonitor",
}

// Reference identifies an object within a namespace.
type Reference struct {
	Group string
	Kind  string
	Name  string
}

// ReferenceTo returns the Reference of object.
func ReferenceTo(object *unstructured.Unstructured) Reference {
	return Reference{Group: object.GroupVersionKind().Group, Kind: object.GetKind(), Name: object.GetName()}
}

// OwnedByOther is the error for an object that exists already and is not controlled by
// what the desired object belongs to.
type OwnedByOther struct {
	Reference
	// OwnerKind and OwnerName say what controls it. They are empty if nothing does.
	OwnerKind, OwnerName string
}

func (e *OwnedByOther) Error() string {
	owner := "it does not belong to this instance"
	if e.OwnerKind != "" {
		owner = fmt.Sprintf("it belongs to the %s %s", e.OwnerKind, e.OwnerName)
	}
	return fmt.Sprintf("%s %s exists already, and %s", e.Kind, e.Name, owner)
}

// Applier applies objects with server-side apply. It takes over fields that
// someone else set, which is what undoes manual changes. It never takes over an
// object that belongs to something else.
type Applier struct {
	client       client.Client
	fieldManager string
}

// NewApplier returns an Applier that owns fields under the name fieldManager.
func NewApplier(kube client.Client, fieldManager string) *Applier {
	return &Applier{client: kube, fieldManager: fieldManager}
}

// Apply applies every object, and stops at the first that fails. It does not
// change objects. If one of them belongs to something else, nothing is applied and the
// error is an *OwnedByOther. Those in owned are not checked: they were applied before.
func (a *Applier) Apply(ctx context.Context, objects []*unstructured.Unstructured, owned ...Reference) error {
	for _, object := range objects {
		if slices.Contains(owned, ReferenceTo(object)) {
			continue
		}
		if err := a.requireOwned(ctx, object); err != nil {
			return err
		}
	}
	ordered := slices.Clone(objects)
	slices.SortStableFunc(ordered, func(x, y *unstructured.Unstructured) int {
		return cmp.Compare(position(x.GetKind()), position(y.GetKind()))
	})
	for _, object := range ordered {
		// The client writes the server's answer into what it is given.
		configuration := client.ApplyConfigurationFromUnstructured(object.DeepCopy())
		if err := a.client.Apply(ctx, configuration, client.FieldOwner(a.fieldManager), client.ForceOwnership); err != nil {
			return fmt.Errorf("apply %s %s: %w", object.GetKind(), object.GetName(), err)
		}
	}
	return nil
}

// requireOwned fails if the object exists and has another controller than the desired one,
// or none. A Helm release of the same name would have such objects. If the desired one has no
// controller, as with tools/devsync, there is nothing to compare.
func (a *Applier) requireOwned(ctx context.Context, desired *unstructured.Unstructured) error {
	owner := metav1.GetControllerOf(desired)
	if owner == nil {
		return nil
	}
	existing := &unstructured.Unstructured{}
	existing.SetGroupVersionKind(desired.GroupVersionKind())
	if err := a.client.Get(ctx, client.ObjectKeyFromObject(desired), existing); err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("read %s %s: %w", desired.GetKind(), desired.GetName(), err)
	}
	return RequireOwner(existing, ReferenceTo(desired), owner.UID)
}

// RequireOwner returns an *OwnedByOther unless owner controls the object.
func RequireOwner(object metav1.Object, reference Reference, owner types.UID) error {
	controller := metav1.GetControllerOf(object)
	switch {
	case controller == nil:
		return &OwnedByOther{Reference: reference}
	case controller.UID != owner:
		return &OwnedByOther{Reference: reference, OwnerKind: controller.Kind, OwnerName: controller.Name}
	default:
		return nil
	}
}

func position(kind string) int {
	if index := slices.Index(kindOrder, kind); index >= 0 {
		return index
	}
	return len(kindOrder)
}

// Prune deletes the referenced objects as far as they exist and owner controls
// them. An object of the same name that belongs to something else stays.
func (a *Applier) Prune(ctx context.Context, namespace string, owner types.UID, obsolete []Reference) error {
	for _, reference := range obsolete {
		if err := a.delete(ctx, namespace, owner, reference); err != nil {
			return fmt.Errorf("delete %s %s: %w", reference.Kind, reference.Name, err)
		}
	}
	return nil
}

func (a *Applier) delete(ctx context.Context, namespace string, owner types.UID, reference Reference) error {
	mapping, err := a.client.RESTMapper().RESTMapping(schema.GroupKind{Group: reference.Group, Kind: reference.Kind})
	if meta.IsNoMatchError(err) {
		return nil // The kind was uninstalled, and its objects with it.
	}
	if err != nil {
		return err
	}
	object := &unstructured.Unstructured{}
	object.SetGroupVersionKind(mapping.GroupVersionKind)
	if err := a.client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: reference.Name}, object); err != nil {
		return client.IgnoreNotFound(err)
	}
	controller := metav1.GetControllerOf(object)
	if controller == nil || controller.UID != owner {
		return nil
	}
	// The precondition makes sure that it is still the object just looked at.
	uid := object.GetUID()
	err = a.client.Delete(ctx, object, client.Preconditions{UID: &uid}, client.PropagationPolicy(metav1.DeletePropagationBackground))
	if apierrors.IsConflict(err) {
		return nil
	}
	return client.IgnoreNotFound(err)
}
