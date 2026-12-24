package stream

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

func TestSession_SendsASnapshotAndThenWhatIsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		a.inventory.instances = []*agentpb.Instance{newTestInstance("a", "1", "ready"), newTestInstance("b", "2", "ready")}
		require.NoError(t, a.outbox.AddControl(t.Context(), ack("1")))
		a.outbox.AddUpdate(newTestInstance("a", "1", "outdated"))
		a.outbox.AddMetrics(batch(1))
		call := a.accept(t)

		assert.Equal(t, []string{"begin", "update a ready", "update b ready", "end", "ack 1", "metrics 1"}, call.expect(t, 6))
		begin, end := call.messages[1], call.messages[4]
		id := begin.GetSnapshotBegin().GetSnapshotId()
		assert.NotEmpty(t, id)
		assert.Equal(t, id, end.GetSnapshotEnd().GetSnapshotId())
		assert.EqualValues(t, 2, end.GetSnapshotEnd().GetInstanceCount())
		assert.Equal(t, id, call.messages[2].GetInstanceUpdate().GetSnapshotId())
		for i, message := range call.messages {
			assert.EqualValues(t, i+1, message.GetSeq())
		}

		// What comes later is sent at once, and is no part of the snapshot.
		a.outbox.AddUpdate(newTestInstance("a", "1", "failed"))
		assert.Equal(t, []string{"update a failed"}, call.expect(t, 1))
		assert.Empty(t, call.messages[7].GetInstanceUpdate().GetSnapshotId())
	})
}

// Otherwise the stream would end again and again, and no instance would be seen any more.
func TestSession_SurvivesTextThatCannotBeSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		a.inventory.instances = []*agentpb.Instance{newTestInstance("a", "1", "\xff"), newTestInstance("b", "2", "ready")}
		a.outbox.AddUpdate(newTestInstance("c", "3", "\xff"))
		require.NoError(t, a.outbox.AddControl(t.Context(), ack("1")))
		assert.Equal(t, []string{"begin", "update a \ufffd", "update b ready", "end", "ack 1"}, a.accept(t).expect(t, 5))
		assert.EqualValues(t, 1, a.portal.connections.Load())
		assert.Equal(t, 1, a.logs.FilterMessageSnippet("not UTF-8").Len())
	})
}

func TestSession_SendsAnotherSnapshotOnRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		call := a.accept(t)
		assert.Equal(t, []string{"begin", "end"}, call.expect(t, 2))

		a.inventory.instances = []*agentpb.Instance{newTestInstance("a", "1", "ready")}
		call.send(t, &agentpb.PortalMessage{Body: &agentpb.PortalMessage_ResyncRequest{ResyncRequest: &agentpb.ResyncRequest{Reason: "test"}}})
		assert.Equal(t, []string{"begin", "update a ready", "end"}, call.expect(t, 3))
		assert.NotEqual(t, call.messages[1].GetSnapshotBegin().GetSnapshotId(), call.messages[3].GetSnapshotBegin().GetSnapshotId())
	})
}

// What had been sent shortly before the connection was lost may not have arrived.
func TestSession_PassesOnCommands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		call := a.accept(t)
		<-a.commands.uncertain
		for _, id := range []string{"1", "2"} {
			call.send(t, &agentpb.PortalMessage{Body: &agentpb.PortalMessage_Command{Command: &agentpb.Command{Id: id}}})
			assert.Equal(t, id, <-a.commands.handled)
		}
		time.Sleep(10 * time.Second)
		assert.Equal(t, "heartbeat", call.expect(t, 3)[2])
		confirmed := time.Now()
		call.send(t, &agentpb.PortalMessage{Body: &agentpb.PortalMessage_HeartbeatAck{
			HeartbeatAck: &agentpb.HeartbeatAck{SentAt: timestamppb.Now()},
		}})
		time.Sleep(10 * time.Second)
		call.finish <- nil
		for range 2 { // The Portal goes away again before it has confirmed anything.
			call = a.accept(t)
			assert.Equal(t, confirmed.Add(-time.Minute), (<-a.commands.uncertain).Local())
			time.Sleep(testInterval / 2)
			call.finish <- nil
		}
	})
}

func TestSession_SendsHeartbeatsWhileThePortalAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		a.inventory.instances = []*agentpb.Instance{newTestInstance("a", "1", "ready")}
		call := a.accept(t)
		call.expect(t, 3)
		start := time.Now()
		for i := range 10 {
			assert.Equal(t, []string{"heartbeat"}, call.expect(t, 1))
			assert.Equal(t, time.Duration(i+1)*testInterval, time.Since(start))
			heartbeat := call.messages[len(call.messages)-1].GetHeartbeat()
			assert.Equal(t, time.Now().UTC(), heartbeat.GetSentAt().AsTime())
			assert.EqualValues(t, 1, heartbeat.GetInstances())
			call.send(t, &agentpb.PortalMessage{Body: &agentpb.PortalMessage_HeartbeatAck{
				HeartbeatAck: &agentpb.HeartbeatAck{SentAt: timestamppb.Now()},
			}})
		}
		assert.EqualValues(t, 1, a.portal.connections.Load())
	})
}

func TestSession_EndsWhenThePortalIsSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		call := a.accept(t)
		start := time.Now()
		<-call.stream.Context().Done()
		assert.Equal(t, silentIntervals*testInterval, time.Since(start))
		a.accept(t)
		assert.Equal(t, 1, a.logs.FilterField(errorField(errSilent)).Len())
	})
}

func TestSession_KeepsWhatItCouldNotSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		call := a.accept(t)
		call.expect(t, 2)
		// The first message fills the buffers, so that the second is stuck.
		require.NoError(t, a.outbox.AddControl(t.Context(), ack(strings.Repeat("x", 1_000_000))))
		require.NoError(t, a.outbox.AddControl(t.Context(), ack("stuck")))
		synctest.Wait()
		close(call.finish)
		synctest.Wait()
		require.NoError(t, a.outbox.AddControl(t.Context(), ack("later")))

		assert.Equal(t, []string{"begin", "end", "ack stuck", "ack later"}, a.accept(t).expect(t, 4))
	})
}

func TestSession_SendsHeartbeatsBetweenTheInstancesOfASnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestAgent(t)
		// More than fits into the buffers of a stream, so that the Agent has to wait.
		for range 100 {
			a.inventory.instances = append(a.inventory.instances, newTestInstance("a", "1", string(make([]byte, 10_000))))
		}
		require.NoError(t, a.outbox.AddControl(t.Context(), ack("1")))
		call := a.accept(t)
		time.Sleep(testInterval + time.Second)
		var heartbeats int
		all := call.expect(t, 103)
		for i, message := range all {
			if message == "heartbeat" {
				heartbeats++
				assert.Less(t, i, 101, "it does not wait for the end")
			}
			if message == "ack 1" {
				assert.Greater(t, i, 101, "nothing else may be part of the snapshot")
			}
		}
		assert.Equal(t, 1, heartbeats)
	})
}
