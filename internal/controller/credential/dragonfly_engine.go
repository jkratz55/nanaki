package credential

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

// dragonflyEngine applies passwords to the pods of a Dragonfly resource. A
// Dragonfly server has one password for clients. Its replicas and the Controller
// use the admin port, which wants none.
type dragonflyEngine struct {
	live    client.Reader
	servers servers
}

func (e *dragonflyEngine) hasGracePeriod() bool { return false }

func (e *dragonflyEngine) blocker(ctx context.Context, credential *v1alpha1.InstanceCredential) (string, error) {
	instance, err := e.instance(ctx, credential)
	if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
		return "the Dragonfly resource does not exist", nil
	}
	if err != nil {
		return "", err
	}
	switch phase := instance.Status.Phase; phase {
	case foreignapi.DragonflyPhaseReady, foreignapi.DragonflyPhaseReadyLegacy:
		return "", nil
	case "":
		return "the instance is being created", nil
	default:
		return "the instance is not ready; its phase is " + phase, nil
	}
}

// introduce does nothing, because there is no way to accept two passwords.
func (e *dragonflyEngine) introduce(context.Context, *v1alpha1.InstanceCredential, passwords) error {
	return nil
}

func (e *dragonflyEngine) switchOver(ctx context.Context, credential *v1alpha1.InstanceCredential, known passwords) error {
	instance, err := e.instance(ctx, credential)
	if err != nil {
		return err
	}
	pods, err := e.pods(ctx, credential)
	if err != nil {
		return err
	}
	if err := checkCount(pods, instance.Spec.Replicas); err != nil {
		return err
	}
	return eachPod(ctx, pods, naming.PortDragonflyAdmin, func(ctx context.Context, address string) error {
		return e.servers.configureDragonfly(ctx, address, known.current)
	})
}

// restore has nothing to do: a server that restarts reads the current password.
func (e *dragonflyEngine) restore(context.Context, *v1alpha1.InstanceCredential, passwords, bool) error {
	return nil
}

// isUnused is true, because only clients connect with the password.
func (e *dragonflyEngine) isUnused(context.Context, *v1alpha1.InstanceCredential, int64) (bool, error) {
	return true, nil
}

func (e *dragonflyEngine) hasForgotten(context.Context, *v1alpha1.InstanceCredential, int64) (bool, error) {
	return true, nil
}

func (e *dragonflyEngine) instance(ctx context.Context, credential *v1alpha1.InstanceCredential) (*foreignapi.Dragonfly, error) {
	object := &unstructured.Unstructured{}
	object.SetGroupVersionKind(foreignapi.DragonflyGVK)
	key := client.ObjectKey{Namespace: credential.Namespace, Name: credential.Spec.InstanceName}
	if err := e.live.Get(ctx, key, object); err != nil {
		return nil, fmt.Errorf("read the Dragonfly resource: %w", err)
	}
	return foreignapi.FromUnstructured[foreignapi.Dragonfly](object)
}

func (e *dragonflyEngine) pods(ctx context.Context, credential *v1alpha1.InstanceCredential) ([]corev1.Pod, error) {
	return listPods(ctx, e.live, credential, nil)
}
