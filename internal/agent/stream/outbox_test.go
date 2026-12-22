package stream

import (
	"context"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

func newTestInstance(name, uid, message string) *agentpb.Instance {
	return &agentpb.Instance{
		Ref:     &agentpb.InstanceRef{Kind: agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, Namespace: "dragonfly", Name: name, Uid: uid},
		Message: message,
	}
}

// ack returns a control message that can be recognised by its ID.
func ack(id string) *agentpb.AgentMessage {
	return &agentpb.AgentMessage{Body: &agentpb.AgentMessage_CommandAck{CommandAck: &agentpb.CommandAck{CommandId: id}}}
}

func batch(seconds int64) *agentpb.MetricsBatch {
	return &agentpb.MetricsBatch{Samples: []*agentpb.MetricSample{{Instance: &agentpb.InstanceRef{Name: strconv.FormatInt(seconds, 10)}}}}
}

// describe names a message in a few letters.
func describe(m *agentpb.AgentMessage) string {
	switch body := m.GetBody().(type) {
	case *agentpb.AgentMessage_CommandAck:
		return "ack " + body.CommandAck.GetCommandId()
	case *agentpb.AgentMessage_InstanceUpdate:
		return "update " + body.InstanceUpdate.GetInstance().GetRef().GetName() + " " + body.InstanceUpdate.GetInstance().GetMessage()
	case *agentpb.AgentMessage_InstanceRemoved:
		return "removed " + body.InstanceRemoved.GetRef().GetName()
	case *agentpb.AgentMessage_MetricsBatch:
		return "metrics " + body.MetricsBatch.GetSamples()[0].GetInstance().GetName()
	case *agentpb.AgentMessage_Heartbeat:
		return "heartbeat"
	case *agentpb.AgentMessage_SnapshotBegin:
		return "begin"
	case *agentpb.AgentMessage_SnapshotEnd:
		return "end"
	case *agentpb.AgentMessage_Hello:
		return "hello"
	default:
		return "unexpected"
	}
}

// drain takes everything out.
func drain(o *Outbox) (all []string) {
	for m := o.next(); m != nil; m = o.next() {
		all = append(all, describe(m))
		o.remove(m)
	}
	return all
}

func TestOutbox_Next_ObeysThePriorityOfTheLanes(t *testing.T) {
	o := NewOutbox(prometheus.NewRegistry())
	assert.Nil(t, o.next())
	o.AddMetrics(batch(1))
	o.AddUpdate(newTestInstance("a", "1", "ready"))
	o.AddRemoval(&agentpb.InstanceRef{Name: "b"}, time.Now())
	require.NoError(t, o.AddControl(t.Context(), ack("1")))
	require.NoError(t, o.AddControl(t.Context(), ack("2")))
	assert.Equal(t, 2.0, testutil.ToFloat64(o.gauges.depth.WithLabelValues(laneControl)))
	assert.Equal(t, 2.0, testutil.ToFloat64(o.gauges.depth.WithLabelValues(laneState)))
	assert.Equal(t, 1.0, testutil.ToFloat64(o.gauges.depth.WithLabelValues(laneMetrics)))

	assert.Same(t, o.next(), o.next(), "a message stays until it is removed")
	assert.Equal(t, []string{"ack 1", "ack 2", "update a ready", "removed b", "metrics 1"}, drain(o))
	for _, lane := range []string{laneControl, laneState, laneMetrics} {
		assert.Zero(t, testutil.ToFloat64(o.gauges.depth.WithLabelValues(lane)), lane)
	}
}

func TestOutbox_KeepsOnlyTheLatestNewsAboutAnInstance(t *testing.T) {
	o := NewOutbox(prometheus.NewRegistry())
	o.AddUpdate(newTestInstance("a", "1", "pending"))
	o.AddUpdate(newTestInstance("b", "2", "ready"))
	sending := o.next()
	o.AddUpdate(newTestInstance("a", "1", "ready"))
	o.remove(sending) // It was replaced meanwhile, and the replacement must not be lost.
	// Another instance of the same name does not hide what happened to the first.
	o.AddRemoval(newTestInstance("a", "1", "").GetRef(), time.Now())
	o.AddUpdate(newTestInstance("a", "3", "pending"))

	assert.Equal(t, []string{"removed a", "update b ready", "update a pending"}, drain(o))
}

func TestOutbox_DiscardState(t *testing.T) {
	o := NewOutbox(prometheus.NewRegistry())
	require.NoError(t, o.AddControl(t.Context(), ack("1")))
	o.AddUpdate(newTestInstance("a", "1", "ready"))
	o.AddMetrics(batch(1))
	o.discardState()
	assert.Equal(t, []string{"ack 1", "metrics 1"}, drain(o))
}

func TestOutbox_AddMetrics_DropsTheOldest(t *testing.T) {
	o := NewOutbox(prometheus.NewRegistry())
	for i := range metricsCapacity + 2 {
		o.AddMetrics(batch(int64(i)))
	}
	assert.Equal(t, 2.0, testutil.ToFloat64(o.gauges.dropped))
	all := drain(o)
	assert.Len(t, all, metricsCapacity)
	assert.Equal(t, "metrics 2", all[0])
}

func TestOutbox_AddControl_WaitsWhileFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := NewOutbox(prometheus.NewRegistry())
		for i := range controlCapacity {
			require.NoError(t, o.AddControl(t.Context(), ack(strconv.Itoa(i))))
		}
		impatient, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		require.ErrorIs(t, o.AddControl(impatient, ack("refused")), context.DeadlineExceeded)

		added := make(chan error, 1)
		go func() { added <- o.AddControl(t.Context(), ack("last")) }()
		synctest.Wait()
		assert.Empty(t, added)
		o.remove(o.next())
		require.NoError(t, <-added)
		all := drain(o)
		assert.Len(t, all, controlCapacity)
		assert.Equal(t, "ack last", all[controlCapacity-1])
	})
}
