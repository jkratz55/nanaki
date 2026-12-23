package commands

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/jkratz55/nanaki/api/openapi"
	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
)

const (
	testReplica = "orders-server-0"
	testProxy   = "orders-haproxy-abc"
)

// newTestInstance returns an instance with a master, a replica and a proxy.
func newTestInstance(kind agentpb.ResourceKind) *agentpb.Instance {
	return &agentpb.Instance{
		Ref: &agentpb.InstanceRef{Kind: kind, Namespace: "redis", Name: "orders", Uid: "orders-uid"},
		Pods: []*agentpb.PodInfo{
			{Name: testReplica, Component: agentpb.Component_COMPONENT_ENGINE},
			{Name: testMaster, Component: agentpb.Component_COMPONENT_ENGINE},
			{Name: testProxy, Component: agentpb.Component_COMPONENT_PROXY},
		},
	}
}

// diagnose runs a diagnostic and checks the form of the result.
func diagnose(
	t *testing.T, d *diagnoser, instance *agentpb.Instance, diagnostic engine.Diagnostic, pod string, params map[string]any,
) (data map[string]any, err error) {
	t.Helper()
	encoded, err := structpb.NewStruct(params)
	require.NoError(t, err)
	command := &agentpb.DiagnosticCommand{Kind: string(diagnostic), Pod: pod, Params: encoded}
	result, err := d.execute(t.Context(), work{
		command: &agentpb.Command{Action: &agentpb.Command_Diagnostic{Diagnostic: command}}, instance: instance,
	})
	if err != nil {
		return nil, err
	}
	requireContract(t, diagnostic, result.content)
	require.Equal(t, agentpb.CommandResult_STATUS_SUCCEEDED, newResult(result, nil, false).GetStatus(), "it can be sent")
	return result.content["data"].(map[string]any), nil
}

// requireContract checks a result against the schema for its kind in the API's contract.
func requireContract(t *testing.T, diagnostic engine.Diagnostic, result map[string]any) {
	t.Helper()
	document, err := openapi.Document()
	require.NoError(t, err)
	schemas := document.Components.Schemas
	schema := schemas["DiagnosticResult"].Value.Discriminator.Mapping[string(diagnostic)].Ref
	require.NotEmpty(t, schema)
	require.NoError(t, schemas[schema[len("#/components/schemas/"):]].Value.VisitJSON(result))
	at, err := time.Parse(time.RFC3339, result["collectedAt"].(string))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), at, time.Minute)
}

func TestNewQuestion(t *testing.T) {
	redis := newTestInstance(agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE)
	tests := []struct {
		name     string
		kind     agentpb.ResourceKind
		question engine.Diagnostic
		pod      string
		params   map[string]any
		want     agentpb.CommandResult_ErrorCode // or none
	}{
		{"master", redis.Ref.Kind, engine.DiagnosticInfo, "", nil, 0},
		{"another pod", redis.Ref.Kind, engine.DiagnosticInfo, testReplica, nil, 0},
		{"all parameters", redis.Ref.Kind, engine.DiagnosticLogs, testProxy, map[string]any{"container": "haproxy", "tailLines": 5, "previous": true}, 0},
		{"a proxy is no server", redis.Ref.Kind, engine.DiagnosticInfo, testProxy, nil, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT},
		{"somebody else's pod", redis.Ref.Kind, engine.DiagnosticLogs, "orders-2-server-0", nil, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT},
		{"logs of what", redis.Ref.Kind, engine.DiagnosticLogs, "", nil, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT},
		{"out of range", redis.Ref.Kind, engine.DiagnosticSlowlog, "", map[string]any{"count": 129}, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT},
		{"no whole number", redis.Ref.Kind, engine.DiagnosticSlowlog, "", map[string]any{"count": 1.5}, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT},
		{"of a newer Portal", redis.Ref.Kind, engine.DiagnosticInfo, "", map[string]any{"depth": 1}, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT},
		{"unknown", redis.Ref.Kind, "exec", "", nil, agentpb.CommandResult_ERROR_CODE_UNSUPPORTED},
		{"of the other engine", agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, engine.DiagnosticSentinel, "", nil, agentpb.CommandResult_ERROR_CODE_UNSUPPORTED},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, err := structpb.NewStruct(tt.params)
			require.NoError(t, err)
			q, err := newQuestion(&agentpb.DiagnosticCommand{Kind: string(tt.question), Pod: tt.pod, Params: params}, newTestInstance(tt.kind))
			if tt.want == 0 {
				require.NoError(t, err)
				assert.Equal(t, tt.pod, q.pod.GetName())
				return
			}
			assert.Equal(t, tt.want, codeOf(t, err))
			assert.True(t, asFailure(err).isRejection, "nothing was attempted")
		})
	}
	q, err := newQuestion(&agentpb.DiagnosticCommand{Kind: "info"}, redis)
	require.NoError(t, err)
	assert.Equal(t, engine.DiagnosticParams{}, q.params, "an Agent gets no parameters at all")
}

func TestAnswer_Encode_ReplacesWhatIsNoText(t *testing.T) {
	result, err := answer{pod: "a", data: map[string]any{"lines": []string{"fine", "\xff\xfe"}}}.encode(engine.DiagnosticLogs, time.Unix(0, 0))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"kind": "logs", "collectedAt": "1970-01-01T00:00:00Z", "pod": "a", "data": map[string]any{"lines": []any{"fine", "\ufffd\ufffd"}},
	}, result)
	result, err = answer{}.encode(engine.DiagnosticPing, time.Now())
	require.NoError(t, err)
	assert.Contains(t, result, "pod")
	assert.Nil(t, result["pod"])
	_, err = answer{data: func() {}}.encode(engine.DiagnosticPing, time.Now())
	assert.Error(t, err)
}

func TestNewDiagnoser_AnswersEveryQuestionOfAnEngine(t *testing.T) {
	d := newDiagnoser(&fakeResolver{access: access.Access{Kind: agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY}}, nil, nil)
	for _, diagnostic := range engine.Diagnostics("redis") {
		_, isServers := serverReaders[diagnostic]
		_, isOther := d.others[diagnostic]
		assert.NotEqual(t, isServers, isOther, diagnostic)
	}
	_, err := d.server.ask(t.Context(), question{diagnostic: "exec"})
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, codeOf(t, err))
}

// asJSON returns everything in a result as text, to look for what must not be there.
func asJSON(t *testing.T, data any) string {
	t.Helper()
	document, err := json.Marshal(data)
	require.NoError(t, err)
	return string(document)
}

func noMaster(context.Context, access.Access, time.Duration) access.Roles { return access.Roles{} }
