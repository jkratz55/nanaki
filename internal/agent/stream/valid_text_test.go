package stream

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

func TestSendable(t *testing.T) {
	const invalid, valid = "a\xffb", "a\ufffdb"
	message := func(text string) *agentpb.AgentMessage {
		return &agentpb.AgentMessage{Seq: 7, Body: &agentpb.AgentMessage_InstanceUpdate{InstanceUpdate: &agentpb.InstanceUpdate{
			SnapshotId: text,
			Instance: &agentpb.Instance{
				Ref: &agentpb.InstanceRef{Name: "orders", Namespace: text}, Labels: map[string]string{"team": text, text: "x"}, DesiredReplicas: 3,
				Pods:      []*agentpb.PodInfo{{Name: "orders-0", Ready: true}, {Name: text, StartedAt: timestamppb.Now()}},
				Endpoints: &agentpb.Endpoints{CaPem: text, Tls: true},
			},
		}}}
	}
	fine := message("fine")
	same, problem := sendable(fine)
	require.NoError(t, problem)
	assert.Same(t, fine, same)

	broken := message(invalid)
	repaired, problem := sendable(broken)
	require.Error(t, problem)
	want := message(valid)
	want.GetInstanceUpdate().GetInstance().GetPods()[1].StartedAt = broken.GetInstanceUpdate().GetInstance().GetPods()[1].GetStartedAt()
	assert.True(t, proto.Equal(want, repaired), "%v", repaired)
	_, err := proto.Marshal(repaired)
	require.NoError(t, err)
	assert.Equal(t, invalid, broken.GetInstanceUpdate().GetSnapshotId(), "the original is shared")

	result := &agentpb.CommandResult{CommandId: "1", Result: &structpb.Struct{Fields: map[string]*structpb.Value{
		"list": structpb.NewListValue(&structpb.ListValue{Values: []*structpb.Value{structpb.NewStringValue(invalid), structpb.NewNumberValue(1)}}),
	}}}
	fixed, problem := sendable(result)
	require.Error(t, problem)
	assert.Equal(t, []any{valid, 1.0}, fixed.GetResult().AsMap()["list"])
}
