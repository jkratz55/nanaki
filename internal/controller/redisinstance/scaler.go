package redisinstance

import (
	"context"
	"fmt"
	"slices"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/apply"
	"github.com/jkratz55/nanaki/internal/controller/rollout"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
	"github.com/jkratz55/nanaki/internal/naming"
)

// scaler does what has to happen before and after an instance gets fewer pods
// (SPEC §8.7.6). Kubernetes removes those with the highest ordinals.
type scaler struct {
	client        client.Client
	lookup        lookup
	observer      *observer
	applier       *apply.Applier
	engine        engine
	rollouts      *rollout.Manager
	retryInterval time.Duration // between two attempts to fail over
}

// prepare makes sure that the master is not among the pods about to be removed.
// Until then it returns a halt, and the StatefulSet must not change.
func (s *scaler) prepare(ctx context.Context, instance *v1alpha1.RedisInstance, statefulSet *appsv1.StatefulSet) error {
	if statefulSet != nil && statefulSet.Spec.Replicas != nil && *statefulSet.Spec.Replicas <= instance.Spec.Replicas {
		return nil // Kubernetes already knows, or this is not a scale-down.
	}
	// The pods count, since the StatefulSet may be missing for a moment.
	pods, err := s.lookup.pods(ctx, instance, naming.ComponentRedis)
	if err != nil {
		return err
	}
	isDoomed := func(ordinal int) bool { return ordinal >= int(instance.Spec.Replicas) }
	if !slices.ContainsFunc(pods, func(p corev1.Pod) bool { return isDoomed(naming.PodOrdinal(p.Name)) }) {
		return nil
	}
	observed, err := s.observer.observe(ctx, instance)
	if err != nil {
		return err
	}
	var doomed []sentinel.Member
	hasSuccessor := false // a pod that stays and has the data
	for i, member := range observed.cluster.Members {
		if isDoomed(member.Ordinal) {
			observed.cluster.Members[i].Leaving = true
			doomed = append(doomed, member)
		} else if server := observed.roles.Servers[member.Ordinal]; server.Role == redisconn.RoleReplica && server.LinkUp {
			hasSuccessor = true
		}
	}
	known, err := s.engine.PreventPromotion(ctx, observed.cluster, doomed)
	if err != nil {
		return fmt.Errorf("prepare to remove pods: %w", err)
	}
	master := observed.roles.Master
	switch {
	case master == nil && !instance.MayHoldData():
		return nil // Nobody has stored anything yet.
	case master == nil:
		return &halt{reason: reasonScalingDown, message: "waiting until it is clear which pod is the master"}
	case !isDoomed(master.Ordinal):
		return nil
	case !known:
		return &halt{reason: reasonScalingDown, message: "waiting until every Sentinel knows which pods are to be removed", retryAfter: stepInterval}
	case !hasSuccessor:
		// A Sentinel would choose one of the others all the same, and their data would be lost.
		return &halt{
			reason: reasonScalingDown, message: "waiting until a pod that stays has a copy of the data", retryAfter: s.retryInterval,
		}
	}
	if err := s.rollouts.FailOver(ctx, instance, observed.cluster, *master); err != nil {
		return &halt{reason: reasonScalingDown, message: "the failover did not succeed: " + err.Error(), retryAfter: s.retryInterval}
	}
	return &halt{reason: reasonScalingDown, message: "the master role is moving to a pod that stays", retryAfter: stepInterval}
}

// cleanUp removes what removed pods leave behind. It returns whether there is
// more to do soon.
func (s *scaler) cleanUp(ctx context.Context, instance *v1alpha1.RedisInstance, observed observation) (busy bool, err error) {
	statefulSet := observed.statefulSet
	if statefulSet == nil || statefulSet.Spec.Replicas == nil || *statefulSet.Spec.Replicas != instance.Spec.Replicas ||
		statefulSet.Status.ObservedGeneration < statefulSet.Generation {
		return false, nil // Pods may still be created or removed.
	}
	if err := s.deleteLeftovers(ctx, instance, observed); err != nil {
		return false, err
	}
	conditions := instance.Status.Conditions
	if !meta.IsStatusConditionTrue(conditions, v1alpha1.ConditionRolloutComplete) || observed.roles.Master == nil {
		return false, nil // Sentinels only find each other again if all is well.
	}
	busy, err = s.engine.ResetStaleMembership(ctx, observed.cluster)
	if err != nil {
		return false, fmt.Errorf("check what the Sentinels know: %w", err)
	}
	return busy, nil
}

// deleteLeftovers deletes the volumes and announce Services of pods that are
// gone. The address of a pod must stay valid for as long as it is running.
func (s *scaler) deleteLeftovers(ctx context.Context, instance *v1alpha1.RedisInstance, observed observation) error {
	isGone := func(ordinal int) bool {
		return ordinal >= int(instance.Spec.Replicas) &&
			!slices.ContainsFunc(observed.pods, func(p corev1.Pod) bool { return naming.PodOrdinal(p.Name) == ordinal })
	}
	for _, ordinal := range observed.cluster.Announced {
		if !isGone(ordinal) {
			continue
		}
		service := apply.Reference{Kind: "Service", Name: naming.RedisAnnounceService(instance.Name, ordinal)}
		if err := s.applier.Prune(ctx, instance.Namespace, instance.UID, []apply.Reference{service}); err != nil {
			return err
		}
	}
	claims, err := s.lookup.dataVolumeClaims(ctx, instance, maxReplicas)
	if err != nil {
		return err
	}
	for i := range claims {
		if !isGone(naming.PodOrdinal(claims[i].Name)) || !claims[i].DeletionTimestamp.IsZero() {
			continue
		}
		if err := s.client.Delete(ctx, &claims[i]); client.IgnoreNotFound(err) != nil {
			return fmt.Errorf("delete PersistentVolumeClaim %s: %w", claims[i].Name, err)
		}
	}
	return nil
}
