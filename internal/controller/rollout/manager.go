package rollout

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
)

// Observation is the state of an instance in the cluster.
type Observation struct {
	StatefulSet *appsv1.StatefulSet
	Pods        []corev1.Pod     // the Redis pods
	Roles       sentinel.View    // what they say
	Cluster     sentinel.Cluster // how to reach them
}

// Dependencies is what a Manager works with.
type Dependencies struct {
	Client client.Client
	// Failover moves the master role, like sentinel.CoordinatedFailover.
	Failover func(ctx context.Context, cluster sentinel.Cluster, oldMaster sentinel.Member, limits sentinel.FailoverLimits) error
	Config   config.RolloutConfig
	Recorder events.EventRecorder
	Metrics  prometheus.Registerer
	Clock    clock.Clock
	Logger   *zap.Logger
}

// Manager carries out what Decide decides.
type Manager struct {
	dependencies Dependencies
	metrics      *metrics
	logger       *zap.Logger
}

// NewManager returns a Manager.
func NewManager(dependencies Dependencies) *Manager {
	return &Manager{
		dependencies: dependencies,
		metrics:      newMetrics(dependencies.Metrics),
		logger:       dependencies.Logger.Named("controller.rollout"),
	}
}

// Advance takes the next step, if one is necessary, and describes it in the
// rollout status of the instance, which the caller saves. A failover makes it
// take up to a minute or so; everything else is quick.
func (m *Manager) Advance(ctx context.Context, instance *v1alpha1.RedisInstance, observed Observation) error {
	snapshot := newSnapshot(instance, observed, m.dependencies.Clock.Now())
	config := m.dependencies.Config
	action := Decide(snapshot, Limits{PodReady: config.PodReadyTimeout, Failover: config.FailoverTimeout, StallRetry: config.StallRetryInterval})
	switch action.Kind {
	case DeletePod:
		if err := m.deletePod(ctx, instance, action); err != nil {
			return err
		}
	case Failover:
		if err := m.FailOver(ctx, instance, observed.Cluster, *observed.Roles.Master); err != nil {
			action = Action{Kind: Stall, Step: action.Step, Pod: action.Pod, Message: "the failover did not succeed: " + err.Error()}
			snapshot.Current = Step{} // The next attempt has to wait from now on.
		}
	}
	m.record(instance, snapshot, action)
	return nil
}

func (m *Manager) deletePod(ctx context.Context, instance *v1alpha1.RedisInstance, action Action) error {
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: instance.Namespace, Name: action.Pod}}
	err := m.dependencies.Client.Delete(ctx, pod, client.Preconditions{UID: &action.UID})
	if apierrors.IsNotFound(err) || apierrors.IsConflict(err) {
		return nil // It has already been replaced.
	}
	if err != nil {
		return fmt.Errorf("delete pod %s: %w", action.Pod, err)
	}
	logging.FromContext(ctx, m.logger).Info("replacing a pod", logging.Pod(action.Pod), zap.String("reason", action.Message))
	m.event(instance, corev1.EventTypeNormal, "PodReplaced", action.Message)
	return nil
}

// FailOver moves the master role away from a pod.
func (m *Manager) FailOver(
	ctx context.Context, instance *v1alpha1.RedisInstance, cluster sentinel.Cluster, oldMaster sentinel.Member,
) error {
	logger := logging.FromContext(ctx, m.logger).With(logging.Pod(naming.RedisPod(instance.Name, oldMaster.Ordinal)))
	logger.Info("starting a failover away from the master")
	m.event(instance, corev1.EventTypeNormal, "FailoverStarted", "moving the master role to another pod")
	config := m.dependencies.Config
	err := m.dependencies.Failover(ctx, cluster, oldMaster, sentinel.FailoverLimits{
		PauseWrites: time.Duration(config.ClientPauseMs) * time.Millisecond,
		CatchUp:     config.CatchUpTimeout,
		Failover:    config.FailoverTimeout,
	})
	if err != nil {
		m.metrics.failovers.WithLabelValues("failed").Inc()
		m.event(instance, corev1.EventTypeWarning, "FailoverFailed", err.Error())
		logger.Warn("the failover did not succeed", zap.Error(err))
		return err
	}
	m.metrics.failovers.WithLabelValues("succeeded").Inc()
	m.event(instance, corev1.EventTypeNormal, "FailoverCompleted", "another pod is the master")
	logger.Info("completed the failover")
	return nil
}

// record updates the rollout status. A rollout begins with the first outdated
// pod, so that a new instance does not have one.
func (m *Manager) record(instance *v1alpha1.RedisInstance, snapshot Snapshot, action Action) {
	status := instance.Status.Rollout
	if action.Kind == None {
		instance.Status.Rollout = nil
		return
	}
	now := metav1.NewTime(m.dependencies.Clock.Now())
	if status == nil {
		if snapshot.UpdateRevision == "" || len(snapshot.outdated()) == 0 { // Without a revision nobody can tell.
			return
		}
		status = &v1alpha1.RolloutStatus{StartedAt: now}
		instance.Status.Rollout = status
	}
	if snapshot.Current.Name != action.Step || snapshot.Current.Pod != action.Pod {
		status.StepStartedAt = now
	}
	status.State = v1alpha1.RolloutInProgress
	if action.Kind == Stall {
		status.State = v1alpha1.RolloutStalled
	}
	if snapshot.UpdateRevision != "" {
		status.TargetRevision = snapshot.UpdateRevision
	}
	status.Step, status.Pod, status.Message = string(action.Step), action.Pod, action.Message
}

// Report announces the beginning, stalling and end of a rollout. The caller
// calls it with the previous status once the new one has been saved, since what
// was not saved happens again.
func (m *Manager) Report(ctx context.Context, instance *v1alpha1.RedisInstance, before *v1alpha1.RolloutStatus) {
	after := instance.Status.Rollout
	logger := logging.FromContext(ctx, m.logger)
	if before == nil && after != nil {
		logger.Info("started a rollout", zap.String("revision", after.TargetRevision))
		m.event(instance, corev1.EventTypeNormal, "RolloutStarted", "replacing outdated pods")
	}
	if before != nil && after == nil {
		duration := m.dependencies.Clock.Now().Sub(before.StartedAt.Time)
		m.metrics.duration.Observe(duration.Seconds())
		logger.Info("completed the rollout", zap.Duration("duration_seconds", duration))
		m.event(instance, corev1.EventTypeNormal, "RolloutCompleted", "every pod is up to date and ready")
	}
	wasStalled := before != nil && before.State == v1alpha1.RolloutStalled
	if after != nil && after.State == v1alpha1.RolloutStalled && !wasStalled {
		logger.Warn("the rollout has stalled", zap.String("reason", after.Message))
		m.event(instance, corev1.EventTypeWarning, "RolloutStalled", after.Message)
	}
}

func (m *Manager) event(instance *v1alpha1.RedisInstance, eventType, reason, message string) {
	m.dependencies.Recorder.Eventf(instance, nil, eventType, reason, "Rollout", "%s", message)
}

func newSnapshot(instance *v1alpha1.RedisInstance, observed Observation, now time.Time) Snapshot {
	snapshot := Snapshot{
		Now:                now,
		DesiredReplicas:    int(instance.Spec.Replicas),
		Generation:         observed.StatefulSet.Generation,
		ObservedGeneration: observed.StatefulSet.Status.ObservedGeneration,
		UpdateRevision:     observed.StatefulSet.Status.UpdateRevision,
		MastersReported:    observed.Roles.MastersReported,
		WasReady:           instance.Status.FirstReadyAt != nil,
	}
	if elected := observed.Roles.Elected; elected != nil {
		snapshot.Elected = naming.RedisPod(instance.Name, elected.Ordinal)
	}
	if master := observed.Roles.Master; master != nil {
		snapshot.Master = naming.RedisPod(instance.Name, master.Ordinal)
	}
	if rollout := instance.Status.Rollout; rollout != nil {
		snapshot.Current = Step{
			Name: StepName(rollout.Step), Pod: rollout.Pod, Since: rollout.StepStartedAt.Time,
			Stalled: rollout.State == v1alpha1.RolloutStalled,
		}
	}
	for _, pod := range observed.Pods {
		snapshot.Pods = append(snapshot.Pods, newPod(pod, observed.Roles))
	}
	slices.SortFunc(snapshot.Pods, func(a, b Pod) int { return cmp.Compare(a.Ordinal, b.Ordinal) })
	return snapshot
}

// redisContainer is the name that the chart gives to the container with the server.
const redisContainer = "redis"

func newPod(pod corev1.Pod, roles sentinel.View) Pod {
	ordinal := naming.PodOrdinal(pod.Name)
	result := Pod{
		Name:         pod.Name,
		UID:          pod.UID,
		Ordinal:      ordinal,
		Revision:     pod.Labels[appsv1.ControllerRevisionHashLabelKey],
		UnreadySince: pod.CreationTimestamp.Time,
		Terminating:  !pod.DeletionTimestamp.IsZero(),
		Replication:  roles.Servers[ordinal],
	}
	for _, container := range pod.Status.ContainerStatuses {
		if container.Name == redisContainer {
			result.Running = container.State.Running != nil
		}
	}
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady {
			result.Ready = condition.Status == corev1.ConditionTrue
			result.UnreadySince = condition.LastTransitionTime.Time
		}
	}
	return result
}
