package rollout

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

// blockedAfter is how long a pod has to be unready until it is taken for the
// reason why Kubernetes does not create the pods after it.
const blockedAfter = time.Minute

// Snapshot is everything a decision depends on.
type Snapshot struct {
	Now                time.Time
	DesiredReplicas    int
	Generation         int64  // of the StatefulSet
	ObservedGeneration int64  // of the StatefulSet
	UpdateRevision     string // of the StatefulSet
	Pods               []Pod  // those that exist
	Elected            string // the pod most Sentinels take for the master, or ""
	Master             string // the pod that is the master beyond doubt, or ""
	MastersReported    int    // pods that call themselves master
	MayHoldData        bool   // clients have been able to connect before
	Current            Step   // the zero value if there is no rollout yet
}

// Pod is the state of one Redis pod.
type Pod struct {
	Name         string
	UID          types.UID
	Ordinal      int
	Revision     string
	Ready        bool
	UnreadySince time.Time // if it is not ready
	Terminating  bool
	Running      bool                  // whether the Redis process runs, whatever its probe says
	Replication  redisconn.Replication // zero if the pod does not answer
}

// inSync reports whether the pod has the instance's data.
func (p Pod) inSync() bool {
	return p.Replication.Role == redisconn.RoleMaster || p.Replication.LinkUp
}

// Step is what a rollout was last doing.
type Step struct {
	Name    StepName
	Pod     string // the pod it concerns, or ""
	Since   time.Time
	Stalled bool
}

// StepName says what a rollout is doing. It is part of the API.
type StepName string

// Steps of a rollout.
const (
	StepWaitForStatefulSet  StepName = "WaitingForStatefulSet"
	StepWaitForPods         StepName = "WaitingForPods"
	StepWaitForPod          StepName = "WaitingForPod"
	StepWaitForSingleMaster StepName = "WaitingForSingleMaster"
	StepWaitForMaster       StepName = "WaitingForMaster"
	StepWaitForReplica      StepName = "WaitingForReplica"
	StepReplacePod          StepName = "ReplacingPod"
	StepFailover            StepName = "FailingOver"
)

// Limits says how long a step may take.
type Limits struct {
	PodReady   time.Duration
	Failover   time.Duration
	StallRetry time.Duration // between two attempts to fail over
}

// ActionKind says what to do.
type ActionKind string

// Kinds of actions.
const (
	None      ActionKind = "None"      // there is no rollout, or it is complete
	Wait      ActionKind = "Wait"      // for something to happen by itself
	Stall     ActionKind = "Stall"     // wait, but tell someone
	DeletePod ActionKind = "DeletePod" // Kubernetes creates it again
	Failover  ActionKind = "Failover"  // away from the pod
)

// Action is the next thing to do.
type Action struct {
	Kind    ActionKind
	Step    StepName
	Pod     string
	UID     types.UID // of the pod
	Message string
}

// Decide returns the next thing to do. The rules are those of SPEC §8.7.2; the
// first that applies counts. Never is a pod deleted while another is missing or
// not ready, unless that pod is what everything else is waiting for.
func Decide(s Snapshot, limits Limits) Action {
	if s.ObservedGeneration < s.Generation || s.UpdateRevision == "" {
		// The revision is still the old one, and so everything would look done.
		return Action{Kind: Wait, Step: StepWaitForStatefulSet, Message: "waiting for Kubernetes to notice the change"}
	}
	outdated := s.outdated()
	if len(outdated) == 0 && (s.Current == Step{} || s.isSettled()) {
		return Action{Kind: None}
	}
	if action, found := s.unblock(outdated); found {
		return action
	}
	if action, found := s.waitForStability(limits); found {
		return action
	}
	if action, found := s.replaceUnready(outdated); found {
		return action
	}
	if s.Master == "" {
		return s.wait(limits.Failover, StepWaitForMaster, "", "no pod is the master beyond doubt")
	}
	if action, found := s.replaceReplica(outdated); found {
		return action
	}
	return s.replaceMaster(limits)
}

// outdated returns the pods to replace, in the order of preference: those without
// a copy of the data first, then from the highest ordinal down.
func (s Snapshot) outdated() []Pod {
	pods := slices.DeleteFunc(slices.Clone(s.Pods), func(p Pod) bool { return p.Revision == s.UpdateRevision })
	slices.SortFunc(pods, func(a, b Pod) int {
		if a.inSync() != b.inSync() {
			if b.inSync() {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Ordinal, a.Ordinal)
	})
	return pods
}

func (s Snapshot) isSettled() bool {
	return len(s.Pods) == s.DesiredReplicas && s.MastersReported <= 1 &&
		!slices.ContainsFunc(s.Pods, func(p Pod) bool { return p.Terminating || !p.Ready || !p.inSync() })
}

// isMaster reports whether a pod is, or might be, the master. If the Controller reaches
// neither the pod nor enough Sentinels, any pod that runs might be it, and still accept
// writes that no replica has.
func (s Snapshot) isMaster(p Pod) bool {
	isUnknown := s.Master == "" && s.Elected == "" && p.Running && p.Replication.Role == ""
	return isUnknown || p.Name == s.Master || p.Name == s.Elected || p.Replication.Role == redisconn.RoleMaster
}

// unblock replaces an outdated pod that keeps Kubernetes from creating the
// missing ones or removing those that are too many, as it does neither while an
// earlier one is not ready. Without this rule, correcting a mistake in the spec
// would have no effect.
func (s Snapshot) unblock(outdated []Pod) (Action, bool) {
	if len(s.Pods) == s.DesiredReplicas || slices.ContainsFunc(s.Pods, func(p Pod) bool { return p.Terminating }) {
		return Action{}, false
	}
	for _, pod := range outdated {
		if pod.Ready {
			continue
		}
		if !s.MayHoldData {
			return replace(pod, "it never became ready"), true // Nobody has stored anything yet.
		}
		if !s.isMaster(pod) && s.Now.Sub(pod.UnreadySince) >= blockedAfter {
			return replace(pod, "it is not ready, and other pods wait for it"), true
		}
	}
	return Action{}, false
}

// waitForStability makes sure that at most one pod is unavailable at a time.
func (s Snapshot) waitForStability(limits Limits) (Action, bool) {
	if len(s.Pods) != s.DesiredReplicas {
		message := fmt.Sprintf("%d of %d pods exist", len(s.Pods), s.DesiredReplicas)
		return s.wait(limits.PodReady, StepWaitForPods, "", message), true
	}
	if s.MastersReported > 1 {
		// Each may have the only copy of some writes. The chart resolves this.
		message := fmt.Sprintf("%d pods report that they are the master", s.MastersReported)
		return s.wait(limits.Failover, StepWaitForSingleMaster, "", message), true
	}
	for _, pod := range s.Pods {
		reason := ""
		switch isUpdated := pod.Revision == s.UpdateRevision; {
		case pod.Terminating:
			reason = "is terminating"
		case isUpdated && !pod.Ready:
			reason = "is not ready"
		case isUpdated && !pod.inSync():
			reason = "is not in sync with the master"
		default:
			continue
		}
		return s.wait(limits.PodReady, StepWaitForPod, pod.Name, fmt.Sprintf("pod %s %s", pod.Name, reason)), true
	}
	return Action{}, false
}

// replaceUnready replaces a pod that serves nobody anyway. The master is an
// exception: it may be slow to answer the probe and still accept writes.
func (s Snapshot) replaceUnready(outdated []Pod) (Action, bool) {
	for _, pod := range outdated {
		if !pod.Ready && !s.isMaster(pod) {
			return replace(pod, "it is outdated and not ready"), true
		}
	}
	return Action{}, false
}

func (s Snapshot) replaceReplica(outdated []Pod) (Action, bool) {
	for _, pod := range outdated {
		if pod.Name != s.Master {
			return replace(pod, "it is outdated"), true
		}
	}
	return Action{}, false
}

// replaceMaster lets an up-to-date replica take over. After that, the old master
// is a replica like any other.
func (s Snapshot) replaceMaster(limits Limits) Action {
	if !slices.ContainsFunc(s.Pods, func(p Pod) bool { return p.Name != s.Master && p.Ready && p.inSync() }) {
		return s.wait(limits.PodReady, StepWaitForReplica, "", "no replica can take over from the master")
	}
	current := s.Current
	if current.Stalled && current.Name == StepFailover && current.Pod == s.Master && s.Now.Sub(current.Since) < limits.StallRetry {
		// Every attempt makes clients wait, so they must not follow each other closely.
		return Action{Kind: Stall, Step: StepFailover, Pod: s.Master, Message: "the last failover did not succeed"}
	}
	return Action{Kind: Failover, Step: StepFailover, Pod: s.Master, Message: fmt.Sprintf("moving the master role away from pod %s", s.Master)}
}

// wait waits, and stalls when the same step has taken longer than limit.
func (s Snapshot) wait(limit time.Duration, step StepName, pod, message string) Action {
	kind := Wait
	if s.Current.Name == step && s.Current.Pod == pod && s.Now.Sub(s.Current.Since) > limit {
		kind = Stall
	}
	return Action{Kind: kind, Step: step, Pod: pod, Message: message}
}

func replace(pod Pod, reason string) Action {
	return Action{
		Kind: DeletePod, Step: StepReplacePod, Pod: pod.Name, UID: pod.UID,
		Message: fmt.Sprintf("replacing pod %s: %s", pod.Name, reason),
	}
}
