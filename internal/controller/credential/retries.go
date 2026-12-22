package credential

import (
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
)

const (
	firstRetryInterval = 5 * time.Second
	lastRetryInterval  = 10 * time.Minute
)

// retries spaces out attempts to do something for a credential that fails. A
// credential is reconciled for many reasons, and none of them is a reason to try
// again early. It is kept in memory only: after a restart everything is tried once.
type retries struct {
	clock clock.Clock

	mu      sync.Mutex
	entries map[types.NamespacedName]retry
}

type retry struct {
	goal     goal
	interval time.Duration
	next     time.Time
}

// goal is what an attempt is about. A new goal has not failed yet.
type goal struct {
	uid        types.UID
	generation int64
	version    int64
}

func newRetries(clock clock.Clock) *retries {
	return &retries{clock: clock, entries: map[types.NamespacedName]retry{}}
}

func goalOf(credential *v1alpha1.InstanceCredential) goal {
	return goal{credential.UID, credential.Generation, credential.Status.PasswordVersion}
}

// wait returns how long to wait before the next attempt, or 0.
func (r *retries) wait(credential *v1alpha1.InstanceCredential) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	known := r.entries[nameOf(credential)]
	if known.goal != goalOf(credential) {
		return 0
	}
	return max(known.next.Sub(r.clock.Now()), 0)
}

// failed records a failed attempt. It returns how long to wait before the next one,
// and whether this was the first.
func (r *retries) failed(credential *v1alpha1.InstanceCredential) (wait time.Duration, isFirst bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	known := r.entries[nameOf(credential)]
	isFirst = known.goal != goalOf(credential)
	interval := firstRetryInterval
	if !isFirst {
		interval = min(2*known.interval, lastRetryInterval)
	}
	r.entries[nameOf(credential)] = retry{goalOf(credential), interval, r.clock.Now().Add(interval)}
	return interval, isFirst
}

// forget is called when an attempt succeeded or the credential is gone.
func (r *retries) forget(credential types.NamespacedName) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.entries, credential)
}

func nameOf(credential *v1alpha1.InstanceCredential) types.NamespacedName {
	return types.NamespacedName{Namespace: credential.Namespace, Name: credential.Name}
}
