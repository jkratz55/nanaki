package redisinstance

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

// lookup reads the objects of an instance.
type lookup struct {
	client client.Reader // may be behind by a moment
	// live is for the StatefulSet, the pods and the Certificate. Right after a change, an old copy
	// would look as if the change had already reached every pod.
	live client.Reader
}

// statefulSet returns the instance's StatefulSet, or nil if there is none.
func (l lookup) statefulSet(ctx context.Context, instance *v1alpha1.RedisInstance) (*appsv1.StatefulSet, error) {
	result := &appsv1.StatefulSet{}
	key := client.ObjectKey{Namespace: instance.Namespace, Name: naming.RedisStatefulSet(instance.Name)}
	if err := l.live.Get(ctx, key, result); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read the StatefulSet: %w", err)
	}
	return result, nil
}

// dataVolumeClaims returns the claims of the first ordinals, as far as they
// exist.
func (l lookup) dataVolumeClaims(ctx context.Context, instance *v1alpha1.RedisInstance, ordinals int) ([]corev1.PersistentVolumeClaim, error) {
	var claims []corev1.PersistentVolumeClaim
	for ordinal := range ordinals {
		claim := corev1.PersistentVolumeClaim{}
		key := client.ObjectKey{Namespace: instance.Namespace, Name: naming.RedisDataVolumeClaim(instance.Name, ordinal)}
		err := l.client.Get(ctx, key, &claim)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read PersistentVolumeClaim %s: %w", key.Name, err)
		}
		claims = append(claims, claim)
	}
	return claims, nil
}

// certificate returns the instance's Certificate, or nil if there is none.
func (l lookup) certificate(ctx context.Context, instance *v1alpha1.RedisInstance) (*foreignapi.Certificate, error) {
	result := foreignapi.NewCertificate()
	key := client.ObjectKey{Namespace: instance.Namespace, Name: naming.Certificate(instance.Name)}
	if err := l.live.Get(ctx, key, result); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read the Certificate: %w", err)
	}
	return foreignapi.FromUnstructured[foreignapi.Certificate](result)
}

// pods returns the pods of a component, or all pods of the instance if component
// is empty.
func (l lookup) pods(ctx context.Context, instance *v1alpha1.RedisInstance, component string) ([]corev1.Pod, error) {
	labels := client.MatchingLabels{naming.LabelInstance: instance.Name}
	if component != "" {
		labels[naming.LabelComponent] = component
	}
	list := &corev1.PodList{}
	if err := l.live.List(ctx, list, client.InNamespace(instance.Namespace), labels); err != nil {
		return nil, fmt.Errorf("list the pods: %w", err)
	}
	return list.Items, nil
}
