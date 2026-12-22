package redisinstance

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/apply"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

// terminator deletes what Kubernetes would not delete by itself, or not in the
// right order (SPEC §8.12).
type terminator struct {
	client  client.Client
	lookup  lookup
	applier *apply.Applier
}

// terminate goes one step further. It returns the step it waits for, or "" if
// nothing is left.
func (t *terminator) terminate(ctx context.Context, instance *v1alpha1.RedisInstance) (waitingFor string, err error) {
	for _, step := range []struct {
		name string
		run  func(context.Context, *v1alpha1.RedisInstance) (done bool, err error)
	}{
		{"pods", t.deletePods},
		{"volumes", t.deleteVolumes},
		{"credential", t.deleteCredential},
		{"certificate", t.deleteCertificate},
	} {
		done, err := step.run(ctx, instance)
		if err != nil {
			return "", fmt.Errorf("delete the instance's %s: %w", step.name, err)
		}
		if !done {
			return step.name, nil
		}
	}
	return "", nil
}

func (t *terminator) deletePods(ctx context.Context, instance *v1alpha1.RedisInstance) (done bool, err error) {
	for _, workload := range []client.Object{
		&appsv1.StatefulSet{ObjectMeta: objectMeta(instance, naming.RedisStatefulSet(instance.Name))},
		&appsv1.Deployment{ObjectMeta: objectMeta(instance, naming.RedisProxy(instance.Name))},
	} {
		if err := t.deleteOwned(ctx, instance, workload, metav1.DeletePropagationForeground); err != nil {
			return false, err
		}
	}
	pods, err := t.lookup.pods(ctx, instance, "")
	return len(pods) == 0, err
}

// deleteVolumes destroys the instance's data. Kubernetes keeps the volumes of a
// StatefulSet unless told otherwise.
func (t *terminator) deleteVolumes(ctx context.Context, instance *v1alpha1.RedisInstance) (done bool, err error) {
	claims, err := t.lookup.dataVolumeClaims(ctx, instance, maxReplicas)
	if err != nil {
		return false, err
	}
	for i := range claims {
		if !claims[i].DeletionTimestamp.IsZero() || isStale(claims[i], instance) {
			continue // A stale one is somebody else's data.
		}
		if err := t.client.Delete(ctx, &claims[i]); client.IgnoreNotFound(err) != nil {
			return false, err
		}
	}
	return true, nil
}

// deleteCredential waits until the credential is gone. Its own finalizer may
// still be removing the password from Key Vault, which must not happen to a new
// instance of the same name.
func (t *terminator) deleteCredential(ctx context.Context, instance *v1alpha1.RedisInstance) (done bool, err error) {
	credential := &v1alpha1.InstanceCredential{}
	err = t.client.Get(ctx, client.ObjectKeyFromObject(instance), credential)
	if apierrors.IsNotFound(err) || err == nil && !metav1.IsControlledBy(credential, instance) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, t.deleteOwned(ctx, instance, credential, metav1.DeletePropagationBackground)
}

// deleteCertificate deletes the certificate before its Secret, which cert-manager
// would create again.
func (t *terminator) deleteCertificate(ctx context.Context, instance *v1alpha1.RedisInstance) (done bool, err error) {
	err = t.applier.Prune(ctx, instance.Namespace, instance.UID, []apply.Reference{
		{Group: foreignapi.CertificateGVK.Group, Kind: foreignapi.CertificateGVK.Kind, Name: naming.Certificate(instance.Name)},
		{Kind: "Secret", Name: naming.RedisProxyCertificateSecret(instance.Name)},
	})
	if err != nil {
		return false, err
	}
	issued := &corev1.Secret{}
	err = t.client.Get(ctx, client.ObjectKey{Namespace: instance.Namespace, Name: naming.CertificateSecret(instance.Name)}, issued)
	if err != nil {
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	}
	if issued.Labels[naming.LabelInstance] != instance.Name {
		return true, nil
	}
	return true, client.IgnoreNotFound(t.client.Delete(ctx, issued))
}

// deleteOwned deletes an object if the instance controls it.
func (t *terminator) deleteOwned(
	ctx context.Context, instance *v1alpha1.RedisInstance, object client.Object, propagation metav1.DeletionPropagation,
) error {
	if err := t.client.Get(ctx, client.ObjectKeyFromObject(object), object); err != nil {
		return client.IgnoreNotFound(err)
	}
	if !metav1.IsControlledBy(object, instance) || !object.GetDeletionTimestamp().IsZero() {
		return nil
	}
	return client.IgnoreNotFound(t.client.Delete(ctx, object, client.PropagationPolicy(propagation)))
}

func objectMeta(instance *v1alpha1.RedisInstance, name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Namespace: instance.Namespace, Name: name}
}
