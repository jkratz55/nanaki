package volume

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/logging"
)

const (
	releaseTimeout      = 30 * time.Second
	releasePollInterval = 200 * time.Millisecond
)

// Reasons why volumes cannot be grown, for the condition VolumesReady.
const (
	ReasonNotSupported = "ExpansionNotSupported"
	ReasonRefused      = "ExpansionRefused"
)

// Refusal says why volumes keep their size. The instance can go on with it, and
// everything else about the instance can still change.
type Refusal struct {
	Reason  string
	Message string
}

func (r *Refusal) Error() string { return r.Message }

// Expander grows volumes.
type Expander struct {
	client   client.Client
	live     client.Reader
	recorder events.EventRecorder
	logger   *zap.Logger
}

// NewExpander returns an Expander. live must read from the API server and not
// from a cache.
func NewExpander(kube client.Client, live client.Reader, recorder events.EventRecorder, logger *zap.Logger) *Expander {
	return &Expander{client: kube, live: live, recorder: recorder, logger: logger.Named("controller.volume")}
}

// Grow requests the instance's volume size for every claim that has asked for
// less. The storage provider then does the work. The error is a *Refusal if the
// cluster does not allow it.
func (e *Expander) Grow(ctx context.Context, instance *v1alpha1.RedisInstance, claims []corev1.PersistentVolumeClaim) error {
	size := instance.Spec.Persistence.Size
	var small []*corev1.PersistentVolumeClaim
	for i := range claims {
		if Requested(claims[i]).Cmp(size) < 0 {
			small = append(small, &claims[i])
		}
	}
	if len(small) == 0 {
		return nil
	}
	if err := e.checkStorageClass(ctx, instance.Spec.Persistence.StorageClassName); err != nil {
		return err
	}
	for _, claim := range small {
		if claim.Status.Phase != corev1.ClaimBound {
			return &Refusal{Reason: "Pending", Message: fmt.Sprintf("%s has no volume yet that could grow", claim.Name)}
		}
		before := claim.DeepCopy()
		claim.Spec.Resources.Requests[corev1.ResourceStorage] = size
		err := e.client.Patch(ctx, claim, client.MergeFrom(before))
		if apierrors.IsForbidden(err) || apierrors.IsInvalid(err) { // such as an exceeded quota
			return &Refusal{Reason: ReasonRefused, Message: fmt.Sprintf("%s cannot grow: %s", claim.Name, err)}
		}
		if err != nil {
			return fmt.Errorf("grow PersistentVolumeClaim %s: %w", claim.Name, err)
		}
	}
	logging.FromContext(ctx, e.logger).Info("growing the volumes", zap.Stringer("size", &size), zap.Int("volumes", len(small)))
	e.recorder.Eventf(instance, nil, corev1.EventTypeNormal, "VolumeExpansionStarted", "GrowVolumes",
		"growing %d volumes to %s", len(small), size.String())
	return nil
}

func (e *Expander) checkStorageClass(ctx context.Context, name string) error {
	class := &storagev1.StorageClass{}
	err := e.live.Get(ctx, client.ObjectKey{Name: name}, class)
	if apierrors.IsNotFound(err) {
		return &Refusal{Reason: ReasonNotSupported, Message: fmt.Sprintf("StorageClass %s does not exist any more", name)}
	}
	if err != nil {
		return fmt.Errorf("read StorageClass %s: %w", name, err)
	}
	if class.AllowVolumeExpansion == nil || !*class.AllowVolumeExpansion {
		return &Refusal{Reason: ReasonNotSupported, Message: fmt.Sprintf("StorageClass %s does not allow volumes to grow", name)}
	}
	return nil
}

// Release deletes the StatefulSet but not its pods, and returns when it is gone.
// The caller must create the new one right away, because until then nobody
// replaces a pod that fails.
func (e *Expander) Release(ctx context.Context, statefulSet *appsv1.StatefulSet) error {
	logging.FromContext(ctx, e.logger).Info("replacing the StatefulSet to change its volume size")
	err := e.client.Delete(ctx, statefulSet, client.PropagationPolicy(metav1.DeletePropagationOrphan), client.Preconditions{UID: &statefulSet.UID})
	if client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("delete the StatefulSet: %w", err)
	}
	err = wait.PollUntilContextTimeout(ctx, releasePollInterval, releaseTimeout, true, func(ctx context.Context) (bool, error) {
		err := e.live.Get(ctx, client.ObjectKeyFromObject(statefulSet), &appsv1.StatefulSet{})
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the old StatefulSet still exists after %s", releaseTimeout)
	}
	if err != nil {
		return fmt.Errorf("wait until the StatefulSet is deleted: %w", err)
	}
	return nil
}

// Requested returns the size a claim asks for.
func Requested(claim corev1.PersistentVolumeClaim) *resource.Quantity {
	return claim.Spec.Resources.Requests.Storage()
}

// EffectiveSize returns the volume size the StatefulSet was created with, or nil
// if there is none.
func EffectiveSize(statefulSet *appsv1.StatefulSet) *resource.Quantity {
	if statefulSet == nil {
		return nil
	}
	for _, template := range statefulSet.Spec.VolumeClaimTemplates {
		if size, ok := template.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
			return &size
		}
	}
	return nil
}
