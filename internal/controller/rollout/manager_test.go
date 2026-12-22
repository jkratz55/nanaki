package rollout

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

type managerFixture struct {
	manager     *Manager
	clock       *clock.Fake
	events      chan string
	instance    *v1alpha1.RedisInstance
	observed    Observation
	failoverErr error
	failedOver  []int
	deleted     []string // name and UID
}

// newManagerFixture has three outdated pods, of which pod 0 is the master.
func newManagerFixture(t *testing.T) *managerFixture {
	t.Helper()
	recorder := events.NewFakeRecorder(100)
	f := &managerFixture{clock: clock.NewFake(testTime), events: recorder.Events, instance: redistest.NewInstance()}
	f.instance.Status.FirstReadyAt = new(metav1.NewTime(testTime))
	f.observed = Observation{
		StatefulSet: &appsv1.StatefulSet{Status: appsv1.StatefulSetStatus{UpdateRevision: "new"}},
		Roles: sentinel.View{
			Master: &sentinel.Member{Ordinal: 0}, Elected: &sentinel.Member{Ordinal: 0}, MastersReported: 1,
			Servers: map[int]redisconn.Replication{0: master, 1: replica, 2: replica},
		},
	}
	for i := range 3 {
		f.observed.Pods = append(f.observed.Pods, corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: fmt.Sprintf("orders-cache-server-%d", i), UID: types.UID(fmt.Sprintf("uid-%d", i)),
				Labels: map[string]string{appsv1.ControllerRevisionHashLabelKey: "old"},
			},
			Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
		})
	}
	f.manager = NewManager(Dependencies{
		Client: interceptor.NewClient(fake.NewClientBuilder().Build(), interceptor.Funcs{
			Delete: func(_ context.Context, _ client.WithWatch, object client.Object, options ...client.DeleteOption) error {
				applied := (&client.DeleteOptions{}).ApplyOptions(options)
				f.deleted = append(f.deleted, object.GetName()+" "+string(*applied.Preconditions.UID))
				return nil
			},
		}),
		Failover: func(_ context.Context, _ sentinel.Cluster, oldMaster sentinel.Member, _ sentinel.FailoverLimits) error {
			f.failedOver = append(f.failedOver, oldMaster.Ordinal)
			return f.failoverErr
		},
		Config: config.Default().Rollout, Recorder: recorder, Metrics: prometheus.NewRegistry(), Clock: f.clock, Logger: zaptest.NewLogger(t),
	})
	return f
}

func (f *managerFixture) advance(t *testing.T) *v1alpha1.RolloutStatus {
	t.Helper()
	before := f.instance.Status.Rollout.DeepCopy()
	require.NoError(t, f.manager.Advance(t.Context(), f.instance, f.observed))
	f.manager.Report(t.Context(), f.instance, before)
	return f.instance.Status.Rollout
}

func (f *managerFixture) update(ordinals ...int) {
	for _, ordinal := range ordinals {
		f.observed.Pods[ordinal].Labels[appsv1.ControllerRevisionHashLabelKey] = "new"
	}
}

func (f *managerFixture) assertEvents(t *testing.T, reasons ...string) {
	t.Helper()
	for _, reason := range reasons {
		require.NotEmpty(t, f.events, reason)
		assert.Contains(t, <-f.events, reason)
	}
	assert.Empty(t, f.events)
}

func TestManager_Advance_FollowsARollout(t *testing.T) {
	f := newManagerFixture(t)
	status := f.advance(t)
	assert.Equal(t, []string{"orders-cache-server-2 uid-2"}, f.deleted)
	assert.Equal(t, v1alpha1.RolloutStatus{
		State: v1alpha1.RolloutInProgress, TargetRevision: "new", Step: "ReplacingPod", Pod: "orders-cache-server-2",
		Message:   "replacing pod orders-cache-server-2: it is outdated",
		StartedAt: metav1.NewTime(testTime), StepStartedAt: metav1.NewTime(testTime),
	}, *status)
	f.assertEvents(t, "PodReplaced", "RolloutStarted")

	// Each step has its own time, or a long rollout would stall although it is fine.
	f.update(1, 2)
	f.observed.Pods[2].Status.Conditions[0].Status = corev1.ConditionFalse
	for range 3 {
		f.clock.Advance(3 * time.Minute)
		status = f.advance(t)
	}
	assert.Equal(t, "WaitingForPod", status.Step)
	assert.Equal(t, testTime.Add(3*time.Minute), status.StepStartedAt.Time)
	assert.Equal(t, testTime, status.StartedAt.Time)

	f.observed.Pods[2].Status.Conditions[0].Status = corev1.ConditionTrue
	status = f.advance(t)
	assert.Equal(t, "FailingOver", status.Step)
	assert.Equal(t, []int{0}, f.failedOver)
	f.assertEvents(t, "FailoverStarted", "FailoverCompleted")

	f.update(0)
	assert.Nil(t, f.advance(t))
	f.assertEvents(t, "RolloutCompleted")
	assert.Equal(t, 1, testutil.CollectAndCount(f.manager.metrics.duration))
	assert.Equal(t, 1.0, testutil.ToFloat64(f.manager.metrics.failovers.WithLabelValues("succeeded")))
}

func TestManager_Advance_TriesAFailedFailoverAgainLater(t *testing.T) {
	f := newManagerFixture(t)
	f.update(1, 2)
	f.failoverErr = errors.New("no Sentinel started a failover")
	status := f.advance(t)
	assert.Equal(t, v1alpha1.RolloutStalled, status.State)
	assert.Contains(t, status.Message, "no Sentinel started a failover")
	f.assertEvents(t, "FailoverStarted", "FailoverFailed", "RolloutStarted", "RolloutStalled")

	f.clock.Advance(time.Minute)
	f.advance(t)
	assert.Len(t, f.failedOver, 1, "clients were made to wait only just now")
	f.clock.Advance(time.Minute)
	f.advance(t)
	assert.Len(t, f.failedOver, 2)
	f.clock.Advance(time.Minute)
	f.advance(t)
	assert.Len(t, f.failedOver, 2, "the second attempt has just failed as well")
	f.clock.Advance(time.Minute)
	f.failoverErr = nil
	assert.Equal(t, v1alpha1.RolloutInProgress, f.advance(t).State)
}

func TestManager_Advance_ANewInstanceHasNoRollout(t *testing.T) {
	f := newManagerFixture(t)
	f.update(0, 1, 2)
	f.observed.Pods = f.observed.Pods[:1]
	assert.Nil(t, f.advance(t))
	f.observed.StatefulSet.Generation = 1
	assert.Nil(t, f.advance(t))
	f.assertEvents(t)
}

// A StatefulSet that was created again says nothing about its pods at first.
func TestManager_Advance_ARecreatedStatefulSetIsNoRollout(t *testing.T) {
	f := newManagerFixture(t)
	f.observed.StatefulSet.Status.UpdateRevision = ""
	assert.Nil(t, f.advance(t))
	f.assertEvents(t)
}
