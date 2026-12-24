package redisinstance

import (
	"context"
	"fmt"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/naming"
)

// terminator deletes what Kubernetes would not delete by itself, or not in the
// right order (SPEC §8.12).
type terminator struct {
	client    client.Client
	lookup    lookup
	certifier *certifier
}

// terminate goes one step further. It returns what it waits for, or "" if nothing is
// left.
func (t *terminator) terminate(ctx context.Context, instance *v1alpha1.RedisInstance) (waitingFor string, err error) {
	for _, step := range []struct {
		name string
		run  func(context.Context, *v1alpha1.RedisInstance) (left []string, err error)
	}{
		{"pods", t.deletePods},
		{"volumes", t.deleteVolumes},
		{"credential", t.deleteCredential},
		{"certificate", t.deleteCertificate},
	} {
		left, err := step.run(ctx, instance)
		if err != nil {
			return "", fmt.Errorf("delete the instance's %s: %w", step.name, err)
		}
		if len(left) > 0 {
			return step.name + " " + strings.Join(left, ", "), nil
		}
	}
	return "", nil
}

// deletePods deletes the workloads, and Kubernetes the pods with them. Pods whose
// StatefulSet is gone already, as during a volume expansion, are deleted here: nothing
// else would.
func (t *terminator) deletePods(ctx context.Context, instance *v1alpha1.RedisInstance) (left []string, err error) {
	for _, workload := range []client.Object{
		&appsv1.StatefulSet{ObjectMeta: objectMeta(instance, naming.RedisStatefulSet(instance.Name))},
		&appsv1.Deployment{ObjectMeta: objectMeta(instance, naming.RedisProxy(instance.Name))},
	} {
		if err := t.deleteOwned(ctx, instance, workload, metav1.DeletePropagationForeground); err != nil {
			return nil, err
		}
	}
	statefulSet, err := t.lookup.statefulSet(ctx, instance)
	if err != nil {
		return nil, err
	}
	pods, err := t.lookup.pods(ctx, instance, "")
	if err != nil {
		return nil, err
	}
	for i := range pods {
		pod := &pods[i]
		left = append(left, pod.Name)
		isOrphan := statefulSet == nil && pod.Labels[naming.LabelComponent] == naming.ComponentRedis
		if !isOrphan || !pod.DeletionTimestamp.IsZero() {
			continue
		}
		if err := t.client.Delete(ctx, pod, client.Preconditions{UID: &pod.UID}); client.IgnoreNotFound(err) != nil {
			return nil, err
		}
	}
	return left, nil
}

// deleteVolumes destroys the instance's data. Kubernetes keeps the volumes of a
// StatefulSet unless told otherwise. It waits until the volumes are gone, because
// a new instance of the same name would refuse to start while they exist.
func (t *terminator) deleteVolumes(ctx context.Context, instance *v1alpha1.RedisInstance) (left []string, err error) {
	// The instance's own StatefulSet is gone. If there is one, the volumes are those of a
	// Helm release that has the same name.
	statefulSet, err := t.lookup.statefulSet(ctx, instance)
	if err != nil {
		return nil, err
	}
	if statefulSet != nil && !metav1.IsControlledBy(statefulSet, instance) {
		return nil, nil
	}
	claims, err := t.lookup.dataVolumeClaims(ctx, instance, maxReplicas)
	if err != nil {
		return nil, err
	}
	for i := range claims {
		if isForeign(claims[i], instance) {
			continue // It is somebody else's data.
		}
		left = append(left, claims[i].Name)
		if !claims[i].DeletionTimestamp.IsZero() {
			continue
		}
		if err := t.client.Delete(ctx, &claims[i]); client.IgnoreNotFound(err) != nil {
			return nil, err
		}
	}
	return left, nil
}

// deleteCredential waits until the credential is gone. Its own finalizer may
// still be removing the password from Key Vault, which must not happen to a new
// instance of the same name.
func (t *terminator) deleteCredential(ctx context.Context, instance *v1alpha1.RedisInstance) (left []string, err error) {
	credential := &v1alpha1.InstanceCredential{}
	err = t.client.Get(ctx, client.ObjectKeyFromObject(instance), credential)
	if apierrors.IsNotFound(err) || err == nil && !metav1.IsControlledBy(credential, instance) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []string{credential.Name}, t.deleteOwned(ctx, instance, credential, metav1.DeletePropagationBackground)
}

func (t *terminator) deleteCertificate(ctx context.Context, instance *v1alpha1.RedisInstance) (left []string, err error) {
	return nil, t.certifier.remove(ctx, instance)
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
