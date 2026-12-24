package rollout

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

var (
	testTime   = time.Date(2026, 12, 21, 15, 4, 5, 0, time.UTC)
	testLimits = Limits{PodReady: 10 * time.Minute, Failover: time.Minute, StallRetry: 2 * time.Minute}
	master     = redisconn.Replication{Role: redisconn.RoleMaster}
	replica    = redisconn.Replication{Role: redisconn.RoleReplica, LinkUp: true}
)

// outdatedCluster returns pods that are all fine, but outdated. Pod 0 is the
// master.
func outdatedCluster(replicas int) Snapshot {
	s := Snapshot{
		Now: testTime, DesiredReplicas: replicas, Generation: 2, ObservedGeneration: 2, UpdateRevision: "new",
		Elected: "pod-0", Master: "pod-0", MastersReported: 1, MayHoldData: true,
	}
	for i := range replicas {
		s.Pods = append(s.Pods, Pod{
			Name: fmt.Sprintf("pod-%d", i), UID: types.UID(fmt.Sprintf("uid-%d", i)), Ordinal: i,
			Revision: "old", Ready: true, Replication: replica,
		})
	}
	s.Pods[0].Replication = master
	return s
}

func update(s *Snapshot, ordinals ...int) {
	for _, ordinal := range ordinals {
		s.Pods[ordinal].Revision = "new"
	}
}

func unready(p *Pod, since time.Duration) { p.Ready, p.UnreadySince = false, testTime.Add(-since) }

func TestDecide(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*Snapshot)
		kind   ActionKind
		step   StepName
		pod    string
	}{
		"nothing is outdated": {func(s *Snapshot) { update(s, 0, 1, 2) }, None, "", ""},
		"the StatefulSet has not been processed": {func(s *Snapshot) {
			update(s, 0, 1, 2)
			s.Generation = 3
		}, Wait, StepWaitForStatefulSet, ""},
		"there is no revision yet": {func(s *Snapshot) { s.UpdateRevision = "" }, Wait, StepWaitForStatefulSet, ""},
		"new instance, still starting": {func(s *Snapshot) {
			update(s, 0, 1, 2)
			s.Pods = s.Pods[:1]
			s.MayHoldData = false
		}, None, "", ""},

		"starts with the last replica":    {func(*Snapshot) {}, DeletePod, StepReplacePod, "pod-2"},
		"continues with the next":         {func(s *Snapshot) { update(s, 2) }, DeletePod, StepReplacePod, "pod-1"},
		"prefers one without data":        {func(s *Snapshot) { s.Pods[1].Replication.LinkUp = false }, DeletePod, StepReplacePod, "pod-1"},
		"hands over when only it is left": {func(s *Snapshot) { update(s, 1, 2) }, Failover, StepFailover, "pod-0"},
		"the old master comes last": {func(s *Snapshot) {
			update(s, 1, 2)
			s.Pods[0].Replication, s.Pods[2].Replication = replica, master
			s.Master, s.Elected = "pod-2", "pod-2"
		}, DeletePod, StepReplacePod, "pod-0"},

		"a pod is missing":     {func(s *Snapshot) { s.Pods = s.Pods[:2] }, Wait, StepWaitForPods, ""},
		"too many pods":        {func(s *Snapshot) { s.DesiredReplicas = 1 }, Wait, StepWaitForPods, ""},
		"a pod is terminating": {func(s *Snapshot) { s.Pods[2].Terminating = true }, Wait, StepWaitForPod, "pod-2"},
		"the new pod is not ready": {func(s *Snapshot) {
			update(s, 2)
			unready(&s.Pods[2], time.Hour)
		}, Wait, StepWaitForPod, "pod-2"},
		"the new pod is still copying": {func(s *Snapshot) {
			update(s, 2)
			s.Pods[2].Replication.LinkUp = false
		}, Wait, StepWaitForPod, "pod-2"},
		"the new pod does not answer": {func(s *Snapshot) {
			update(s, 2)
			s.Pods[2].Replication = redisconn.Replication{}
		}, Wait, StepWaitForPod, "pod-2"},
		"the last pod is not ready": {func(s *Snapshot) {
			update(s, 0, 1, 2)
			unready(&s.Pods[0], time.Second)
			s.Current = Step{Name: StepReplacePod, Pod: "pod-0", Since: testTime}
		}, Wait, StepWaitForPod, "pod-0"},

		"two masters": {func(s *Snapshot) {
			s.Pods[2].Replication = master
			s.Master, s.MastersReported = "", 2
		}, Wait, StepWaitForSingleMaster, ""},
		"no master": {func(s *Snapshot) {
			s.Master, s.Elected, s.MastersReported = "", "", 0
			s.Pods[0].Replication = replica
		}, Wait, StepWaitForMaster, ""},

		"an outdated pod that is not ready comes first": {func(s *Snapshot) { unready(&s.Pods[1], 0) }, DeletePod, StepReplacePod, "pod-1"},
		"even without a master": {func(s *Snapshot) {
			unready(&s.Pods[1], 0)
			s.Master, s.Elected = "", ""
		}, DeletePod, StepReplacePod, "pod-1"},
		"but not the master": {func(s *Snapshot) { unready(&s.Pods[0], time.Hour) }, DeletePod, StepReplacePod, "pod-2"},
		"nor one that says it is": {func(s *Snapshot) {
			unready(&s.Pods[0], time.Hour)
			s.Master, s.Elected = "", ""
		}, Wait, StepWaitForMaster, ""},
		"nor one the Sentinels take for it": {func(s *Snapshot) {
			unready(&s.Pods[0], time.Hour)
			s.Pods[0].Replication = redisconn.Replication{}
			s.Master, s.MastersReported = "", 0
		}, Wait, StepWaitForMaster, ""},
	} {
		t.Run(name, func(t *testing.T) {
			snapshot := outdatedCluster(3)
			tt.change(&snapshot)
			got := Decide(snapshot, testLimits)
			assert.Equal(t, tt.kind, got.Kind, got.Message)
			assert.Equal(t, tt.step, got.Step)
			assert.Equal(t, tt.pod, got.Pod)
			if got.Kind == DeletePod {
				assert.Equal(t, "uid-"+tt.pod[len("pod-"):], string(got.UID), "another pod of that name must survive")
			}
		})
	}
}

// Kubernetes creates no further pods while an earlier one is not ready. If that
// one is broken because of a mistake, the correction has to reach it.
func TestDecide_ReplacesAPodThatBlocksOthers(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*Snapshot)
		want   ActionKind
	}{
		"the first pod never started": {func(s *Snapshot) {
			s.Pods, s.MayHoldData = s.Pods[:1], false
			s.Pods[0].Replication, s.Master, s.Elected = redisconn.Replication{}, "", ""
			unready(&s.Pods[0], time.Second)
		}, DeletePod},
		"Redis runs, but the pod was never ready": {func(s *Snapshot) {
			s.Pods, s.MayHoldData = s.Pods[:1], false
			unready(&s.Pods[0], time.Second)
		}, DeletePod},
		"a replica never started, but clients have written to the master": {func(s *Snapshot) {
			s.Pods, s.Pods[1].Replication, s.Pods[1].Running = s.Pods[:2], redisconn.Replication{}, true
			s.Master, s.Elected, s.MastersReported = "", "", 0
			s.Pods[0].Replication = redisconn.Replication{}
			s.Pods[0].Running = true
			unready(&s.Pods[0], time.Hour)
		}, Wait},
		"a pod added by scaling up": {func(s *Snapshot) {
			s.DesiredReplicas = 5
			unready(&s.Pods[2], time.Hour)
		}, DeletePod},
		"it may only be slow": {func(s *Snapshot) {
			s.DesiredReplicas = 5
			unready(&s.Pods[2], time.Second)
		}, Wait},
		"it is the master, which has data": {func(s *Snapshot) {
			s.DesiredReplicas = 5
			unready(&s.Pods[0], time.Hour)
		}, Wait},
		"it is up to date": {func(s *Snapshot) {
			s.DesiredReplicas = 5
			update(s, 2)
			unready(&s.Pods[2], time.Hour)
		}, Wait},
		"it runs, but nobody can say whether it is the master": {func(s *Snapshot) {
			s.DesiredReplicas = 5
			unready(&s.Pods[2], time.Hour)
			s.Master, s.Elected, s.Pods[2].Replication, s.Pods[2].Running = "", "", redisconn.Replication{}, true
		}, Wait},
		"it keeps Kubernetes from removing others": {func(s *Snapshot) {
			s.DesiredReplicas = 1
			unready(&s.Pods[1], time.Hour)
		}, DeletePod},
		"another pod is on its way out": {func(s *Snapshot) {
			s.DesiredReplicas = 5
			s.Pods[1].Terminating = true
			unready(&s.Pods[2], time.Hour)
		}, Wait},
	} {
		t.Run(name, func(t *testing.T) {
			snapshot := outdatedCluster(3)
			tt.change(&snapshot)
			assert.Equal(t, tt.want, Decide(snapshot, testLimits).Kind)
		})
	}
}

// The network between the Controller and the pods may be down, and not the pods.
func TestDecide_DeletesNothingThatMightBeTheMaster(t *testing.T) {
	s := outdatedCluster(3)
	s.Master, s.Elected, s.MastersReported = "", "", 0
	for i := range s.Pods {
		s.Pods[i].Replication, s.Pods[i].Running = redisconn.Replication{}, true
	}
	unready(&s.Pods[0], time.Hour) // Its probe times out, but it accepts writes.
	assert.Equal(t, Action{Kind: Wait, Step: StepWaitForMaster, Message: "no pod is the master beyond doubt"}, Decide(s, testLimits))

	s.Pods[0].Running = false // This one accepts nothing.
	assert.Equal(t, DeletePod, Decide(s, testLimits).Kind)

	s.Pods[0].Running, s.Elected = true, "pod-1" // The Sentinels know better.
	assert.Equal(t, DeletePod, Decide(s, testLimits).Kind)
}

func TestDecide_StallsWhenAStepTakesTooLong(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*Snapshot)
		step   Step
		limit  time.Duration
	}{
		"pods": {func(s *Snapshot) { s.Pods = s.Pods[:2] }, Step{Name: StepWaitForPods}, testLimits.PodReady},
		"pod": {func(s *Snapshot) {
			update(s, 2)
			unready(&s.Pods[2], 0)
		}, Step{Name: StepWaitForPod, Pod: "pod-2"}, testLimits.PodReady},
		"masters": {func(s *Snapshot) { s.MastersReported = 2 }, Step{Name: StepWaitForSingleMaster}, testLimits.Failover},
		"master":  {func(s *Snapshot) { s.Master = "" }, Step{Name: StepWaitForMaster}, testLimits.Failover},
	} {
		t.Run(name, func(t *testing.T) {
			snapshot := outdatedCluster(3)
			tt.change(&snapshot)
			snapshot.Current = tt.step
			snapshot.Current.Since = testTime.Add(-tt.limit)
			assert.Equal(t, Wait, Decide(snapshot, testLimits).Kind)
			snapshot.Current.Since = testTime.Add(-tt.limit - time.Second)
			assert.Equal(t, Stall, Decide(snapshot, testLimits).Kind)

			// The time of another step says nothing about this one.
			snapshot.Current.Name = StepReplacePod
			assert.Equal(t, Wait, Decide(snapshot, testLimits).Kind)
		})
	}
}

func TestDecide_PausesBetweenFailoverAttempts(t *testing.T) {
	snapshot := outdatedCluster(3)
	update(&snapshot, 1, 2)
	snapshot.Current = Step{Name: StepFailover, Pod: "pod-0", Since: testTime.Add(-time.Minute), Stalled: true}
	assert.Equal(t, Stall, Decide(snapshot, testLimits).Kind)
	snapshot.Now = testTime.Add(time.Minute)
	assert.Equal(t, Failover, Decide(snapshot, testLimits).Kind)
}

// simulation plays Kubernetes, Sentinel and the Manager.
type simulation struct {
	Snapshot
	podTakes  time.Duration // until a new pod is ready
	readyAt   time.Time
	failovers int
	deleted   []string
}

func (s *simulation) advance(t *testing.T) (done bool) {
	action := Decide(s.Snapshot, testLimits)
	if (s.Current.Name != action.Step) || (s.Current.Pod != action.Pod) {
		s.Current = Step{Name: action.Step, Pod: action.Pod, Since: s.Now}
	}
	switch action.Kind {
	case None:
		return true
	case Stall:
		require.Fail(t, "stalled", action.Message)
	case DeletePod:
		require.True(t, s.isSettled(), "%s was deleted although another pod was unavailable", action.Pod)
		require.NotEqual(t, s.Master, action.Pod)
		s.deleted = append(s.deleted, action.Pod)
		for i := range s.Pods {
			if s.Pods[i].Name == action.Pod {
				s.Pods[i] = Pod{Name: action.Pod, Ordinal: i, Revision: s.UpdateRevision, UnreadySince: s.Now}
			}
		}
		s.readyAt = s.Now.Add(s.podTakes)
	case Failover:
		s.failovers++
		for i := range s.Pods {
			s.Pods[i].Replication = replica
		}
		last := len(s.Pods) - 1
		s.Pods[last].Replication = master
		s.Master, s.Elected = s.Pods[last].Name, s.Pods[last].Name
	}
	s.Now = s.Now.Add(5 * time.Second)
	for i := range s.Pods {
		if !s.Pods[i].Ready && !s.Now.Before(s.readyAt) {
			s.Pods[i].Ready, s.Pods[i].Replication = true, replica
		}
	}
	return false
}

func TestDecide_ACompleteRolloutHasOneFailover(t *testing.T) {
	for _, replicas := range []int{3, 5, 7} {
		t.Run(fmt.Sprintf("%d replicas", replicas), func(t *testing.T) {
			simulation := simulation{Snapshot: outdatedCluster(replicas), podTakes: 9 * time.Minute}
			steps := 0
			for !simulation.advance(t) {
				steps++
				require.Less(t, steps, 1000)
			}
			assert.Equal(t, 1, simulation.failovers)
			assert.Len(t, simulation.deleted, replicas)
			assert.Equal(t, "pod-0", simulation.deleted[replicas-1], "the old master is the last")
			assert.True(t, simulation.isSettled(), "it is not over before the last pod is ready")
		})
	}
}
