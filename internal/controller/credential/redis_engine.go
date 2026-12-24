package credential

import (
	"context"
	"fmt"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/volume"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

// redisEngine applies passwords to the Redis servers and Sentinels of a
// RedisInstance.
type redisEngine struct {
	live    client.Reader
	servers servers
}

func (e *redisEngine) hasGracePeriod() bool { return true }

// blocker waits for the instance to be at rest. A rotation ends by replacing the
// pods, which must not get mixed up with an upgrade or with volumes that grow. Whatever
// else is wrong does not matter: a volume that cannot grow, or a certificate that cannot be
// renewed, may stay like that for good.
func (e *redisEngine) blocker(ctx context.Context, credential *v1alpha1.InstanceCredential) (string, error) {
	instance, err := e.instance(ctx, credential)
	if apierrors.IsNotFound(err) {
		return "the RedisInstance does not exist", nil
	}
	if err != nil {
		return "", err
	}
	conditions := instance.Status.Conditions
	switch {
	case instance.Spec.Paused:
		return "the instance is paused", nil
	case instance.Status.ObservedGeneration < instance.Generation:
		return "the last change of the instance has not been applied yet", nil
	case !meta.IsStatusConditionTrue(conditions, v1alpha1.ConditionRolloutComplete):
		return "the instance's pods are being replaced", nil
	case !meta.IsStatusConditionTrue(conditions, v1alpha1.ConditionAvailable):
		return "the instance has no master or no HAProxy", nil
	}
	volumes := meta.FindStatusCondition(conditions, v1alpha1.ConditionVolumesReady)
	if volumes == nil || volumes.Status != metav1.ConditionTrue && volumes.Reason != volume.ReasonNotSupported && volumes.Reason != volume.ReasonRefused {
		return "the instance's volumes are not ready", nil
	}
	return "", nil
}

// introduce only adds a password. Until every server has it, nobody may use it to
// connect to another.
func (e *redisEngine) introduce(ctx context.Context, credential *v1alpha1.InstanceCredential, known passwords) error {
	pods, err := e.everyPod(ctx, credential)
	if err != nil {
		return err
	}
	return eachPod(ctx, pods, naming.PortPrimary, func(ctx context.Context, address string) error {
		return e.servers.configureRedis(ctx, address, redisChange{
			known: []secret.Value{known.current, known.next}, accept: []secret.Value{known.next},
		})
	})
}

func (e *redisEngine) switchOver(ctx context.Context, credential *v1alpha1.InstanceCredential, known passwords) error {
	pods, err := e.everyPod(ctx, credential)
	if err != nil {
		return err
	}
	if err := e.configure(ctx, pods, known, true); err != nil {
		return err
	}
	return eachPod(ctx, pods, naming.PortSentinel, func(ctx context.Context, address string) error {
		return e.servers.configureSentinel(ctx, address, known.current)
	})
}

// restore leaves the Sentinels alone: they write the password to their
// configuration, so they still have it after a restart.
func (e *redisEngine) restore(ctx context.Context, credential *v1alpha1.InstanceCredential, known passwords, keepPrevious bool) error {
	pods, err := listPods(ctx, e.live, credential, client.MatchingLabels{naming.LabelComponent: naming.ComponentRedis})
	if err != nil {
		return err
	}
	return e.configure(ctx, pods, known, keepPrevious)
}

func (e *redisEngine) configure(ctx context.Context, pods []corev1.Pod, known passwords, keepPrevious bool) error {
	change := redisChange{
		known: []secret.Value{known.current}, accept: []secret.Value{known.current}, forMaster: known.current,
	}
	if !known.previous.IsEmpty() {
		change.known = append(change.known, known.previous)
		if keepPrevious {
			change.accept = append(change.accept, known.previous)
		}
	}
	return eachPod(ctx, pods, naming.PortPrimary, func(ctx context.Context, address string) error {
		return e.servers.configureRedis(ctx, address, change)
	})
}

// isUnused looks at the HAProxy pods, which read the password when they start. One that
// cannot be replaced, for lack of a node or an image, keeps the others from being replaced.
func (e *redisEngine) isUnused(ctx context.Context, credential *v1alpha1.InstanceCredential, version int64) (bool, error) {
	pods, err := listPods(ctx, e.live, credential, client.MatchingLabels{naming.LabelComponent: naming.ComponentProxy})
	if err != nil {
		return false, err
	}
	hasNew := false
	for _, pod := range pods {
		switch isNew := pod.Annotations[naming.AnnotationCredentialsVersion] == strconv.FormatInt(version, 10); {
		case !isAlive(pod):
		case !isNew:
			return false, nil
		case isReady(pod):
			hasNew = true
		}
	}
	return hasNew, nil
}

// hasForgotten looks at the pods themselves. The status of the instance may still
// describe the time before it noticed that it has to replace them.
func (e *redisEngine) hasForgotten(ctx context.Context, credential *v1alpha1.InstanceCredential, version int64) (bool, error) {
	instance, err := e.instance(ctx, credential)
	if err != nil {
		return false, client.IgnoreNotFound(err)
	}
	pods, err := listPods(ctx, e.live, credential, client.MatchingLabels{naming.LabelComponent: naming.ComponentRedis})
	if err != nil || len(pods) < int(instance.Spec.Replicas) {
		return false, err
	}
	for _, pod := range pods {
		isNew := pod.Annotations[naming.AnnotationCredentialsVersion] == strconv.FormatInt(version, 10)
		if !isNew || !isReady(pod) {
			return false, nil
		}
	}
	return true, nil
}

func (e *redisEngine) instance(ctx context.Context, credential *v1alpha1.InstanceCredential) (*v1alpha1.RedisInstance, error) {
	instance := &v1alpha1.RedisInstance{}
	key := client.ObjectKey{Namespace: credential.Namespace, Name: credential.Spec.InstanceName}
	if err := e.live.Get(ctx, key, instance); err != nil {
		return nil, fmt.Errorf("read the RedisInstance: %w", err)
	}
	return instance, nil
}

// everyPod returns the pods, or an error if one is missing.
func (e *redisEngine) everyPod(ctx context.Context, credential *v1alpha1.InstanceCredential) ([]corev1.Pod, error) {
	instance, err := e.instance(ctx, credential)
	if err != nil {
		return nil, err
	}
	pods, err := listPods(ctx, e.live, credential, client.MatchingLabels{naming.LabelComponent: naming.ComponentRedis})
	if err != nil {
		return nil, err
	}
	return pods, checkCount(pods, instance.Spec.Replicas)
}
