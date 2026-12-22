package stream

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

const (
	controlCapacity = 1024
	metricsCapacity = 64
)

// Lanes of the Outbox, as named in the metrics.
const (
	laneControl = "control"
	laneState   = "state"
	laneMetrics = "metrics"
)

// instanceKey identifies one Kubernetes object. The UID is part of it, so that an
// instance and a later one of the same name do not hide each other.
type instanceKey struct {
	kind                 agentpb.ResourceKind
	namespace, name, uid string
}

// stateChange is the latest news about one instance.
type stateChange struct {
	key     instanceKey
	message *agentpb.AgentMessage
}

// Outbox holds what is waiting to be sent to the Portal, in three lanes with rules of
// their own (SPEC §11.2). It is safe for concurrent use.
type Outbox struct {
	mu      sync.Mutex
	control []*agentpb.AgentMessage
	state   []stateChange // at most one per instance
	metrics []*agentpb.AgentMessage

	slots  chan struct{} // holds one entry for each message in the control lane
	wake   chan struct{} // holds one entry if something was added
	gauges outboxMetrics
}

// NewOutbox returns an empty Outbox.
func NewOutbox(registerer prometheus.Registerer) *Outbox {
	return &Outbox{
		slots: make(chan struct{}, controlCapacity), wake: make(chan struct{}, 1), gauges: newOutboxMetrics(registerer),
	}
}

// AddControl queues news about a command. None of it is ever discarded; if too much is
// waiting, AddControl waits too, and returns an error only if the context ends.
func (o *Outbox) AddControl(ctx context.Context, message *agentpb.AgentMessage) error {
	select {
	case o.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	o.change(func() { o.control = append(o.control, message) })
	return nil
}

// AddUpdate queues the present state of an instance. It replaces older news about the
// same instance.
func (o *Outbox) AddUpdate(instance *agentpb.Instance) {
	o.addState(instance.GetRef(), &agentpb.AgentMessage{
		Body: &agentpb.AgentMessage_InstanceUpdate{InstanceUpdate: &agentpb.InstanceUpdate{Instance: instance}},
	})
}

// AddRemoval queues the news that an instance is gone. It replaces older news about the
// same instance.
func (o *Outbox) AddRemoval(ref *agentpb.InstanceRef, at time.Time) {
	o.addState(ref, &agentpb.AgentMessage{
		Body: &agentpb.AgentMessage_InstanceRemoved{InstanceRemoved: &agentpb.InstanceRemoved{Ref: ref, RemovedAt: timestamppb.New(at)}},
	})
}

func (o *Outbox) addState(ref *agentpb.InstanceRef, message *agentpb.AgentMessage) {
	added := stateChange{
		key:     instanceKey{kind: ref.GetKind(), namespace: ref.GetNamespace(), name: ref.GetName(), uid: ref.GetUid()},
		message: message,
	}
	o.change(func() {
		sameInstance := func(s stateChange) bool { return s.key == added.key }
		if i := slices.IndexFunc(o.state, sameInstance); i >= 0 {
			o.state[i] = added
			return
		}
		o.state = append(o.state, added)
	})
}

// AddMetrics queues measurements. If too many batches are waiting, the oldest is
// discarded.
func (o *Outbox) AddMetrics(batch *agentpb.MetricsBatch) {
	o.change(func() {
		if len(o.metrics) == metricsCapacity {
			o.metrics = slices.Delete(o.metrics, 0, 1)
			o.gauges.dropped.Inc()
		}
		o.metrics = append(o.metrics, &agentpb.AgentMessage{Body: &agentpb.AgentMessage_MetricsBatch{MetricsBatch: batch}})
	})
}

// change calls add with the lock held and announces that there is something to send.
func (o *Outbox) change(add func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	add()
	o.measure()
	select {
	case o.wake <- struct{}{}:
	default: // Already announced.
	}
}

// next returns the message to send next, or nil. It stays in the Outbox until remove
// is called, so that it is not lost if the stream breaks.
func (o *Outbox) next() *agentpb.AgentMessage {
	o.mu.Lock()
	defer o.mu.Unlock()
	switch {
	case len(o.control) > 0:
		return o.control[0]
	case len(o.state) > 0:
		return o.state[0].message
	case len(o.metrics) > 0:
		return o.metrics[0]
	default:
		return nil
	}
}

// remove takes a message out that next returned and that has been sent. It may have
// been replaced or discarded meanwhile, in which case nothing happens.
func (o *Outbox) remove(sent *agentpb.AgentMessage) {
	o.mu.Lock()
	defer o.mu.Unlock()
	isSent := func(m *agentpb.AgentMessage) bool { return m == sent }
	if i := slices.IndexFunc(o.control, isSent); i >= 0 {
		o.control = slices.Delete(o.control, i, i+1)
		<-o.slots
	}
	o.state = slices.DeleteFunc(o.state, func(s stateChange) bool { return isSent(s.message) })
	o.metrics = slices.DeleteFunc(o.metrics, isSent)
	o.measure()
}

// discardState forgets the news about instances, because a snapshot will tell all.
func (o *Outbox) discardState() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.state = nil
	o.measure()
}

// measure updates the metrics. The caller holds the lock.
func (o *Outbox) measure() {
	o.gauges.depth.WithLabelValues(laneControl).Set(float64(len(o.control)))
	o.gauges.depth.WithLabelValues(laneState).Set(float64(len(o.state)))
	o.gauges.depth.WithLabelValues(laneMetrics).Set(float64(len(o.metrics)))
}
