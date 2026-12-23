package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/instancespec"
)

// question is a request for a diagnostic that has passed all checks.
type question struct {
	diagnostic engine.Diagnostic
	params     engine.DiagnosticParams
	instance   *agentpb.Instance
	pod        *agentpb.PodInfo // the one asked for, or nil
}

// answer is the result of a diagnostic.
type answer struct {
	pod  string // that the data is from, or "" if it is about the whole instance
	data any    // becomes JSON
}

// source answers some of the questions. An error should be a failure.
type source interface {
	ask(ctx context.Context, question question) (answer, error)
}

// diagnoser looks into an instance without changing anything (SPEC §11.8.3).
type diagnoser struct {
	server source // for all others
	others map[engine.Diagnostic]source
}

func newDiagnoser(resolver Resolver, kubernetes client.Client, pods corev1client.PodsGetter) *diagnoser {
	servers := newServers(resolver)
	return &diagnoser{server: serverSource{servers: servers}, others: map[engine.Diagnostic]source{
		engine.DiagnosticSentinel: sentinelSource{servers: servers},
		engine.DiagnosticPing:     pingSource{servers: servers},
		engine.DiagnosticEvents:   eventSource{kubernetes: kubernetes, pageSize: 500},
		engine.DiagnosticLogs:     logSource{pods: pods, timeout: 20 * time.Second},
	}}
}

// execute implements executor.
func (d *diagnoser) execute(ctx context.Context, work work) (output, error) {
	question, err := newQuestion(work.command.GetDiagnostic(), work.instance)
	if err != nil {
		return output{}, err
	}
	source, ok := d.others[question.diagnostic]
	if !ok {
		source = d.server
	}
	answer, err := source.ask(ctx, question)
	if err != nil {
		return output{}, err
	}
	content, err := answer.encode(question.diagnostic, time.Now())
	return output{content: content}, err
}

// newQuestion checks a command. The Portal has done so too, but it does not know the pods as
// well, and an Agent need not trust it.
func newQuestion(command *agentpb.DiagnosticCommand, instance *agentpb.Instance) (question, error) {
	q := question{diagnostic: engine.Diagnostic(command.GetKind()), instance: instance}
	if !engine.SupportsDiagnostic(engineOf(instance), q.diagnostic) {
		return q, newRejection(agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, "This diagnostic does not exist for this instance.")
	}
	var err error
	if q.params, err = readParams(command.GetParams()); err != nil {
		return q, newRejection(agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, "The parameters are not understood: %v", err)
	}
	q.params.Pod = command.GetPod()
	if wrong := q.params.Check(q.diagnostic); len(wrong) > 0 {
		return q, newRejection(agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, "The parameter %v.", wrong[0])
	}
	if q.params.Pod == "" {
		return q, nil
	}
	i := slices.IndexFunc(instance.GetPods(), func(pod *agentpb.PodInfo) bool { return pod.GetName() == q.params.Pod })
	if i < 0 {
		return q, newRejection(agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, "The instance has no pod %s.", q.params.Pod)
	}
	q.pod = instance.GetPods()[i]
	if q.diagnostic != engine.DiagnosticLogs && q.pod.GetComponent() != agentpb.Component_COMPONENT_ENGINE {
		return q, newRejection(agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, "The pod %s is only a proxy.", q.params.Pod)
	}
	return q, nil
}

func engineOf(instance *agentpb.Instance) instancespec.Engine {
	if instance.GetRef().GetKind() == agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY {
		return instancespec.EngineDragonfly
	}
	return instancespec.EngineRedis
}

// readParams reads the parameters of a command, and does not ignore any.
func readParams(params *structpb.Struct) (engine.DiagnosticParams, error) {
	var result engine.DiagnosticParams
	if params == nil {
		return result, nil
	}
	document, err := json.Marshal(params.AsMap())
	if err != nil {
		return result, err
	}
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil && err != io.EOF {
		return result, err
	}
	return result, nil
}

// encode returns the answer in the form of the API. On the way through JSON, whatever is not
// valid text in keys, log lines and the like is replaced.
func (a answer) encode(diagnostic engine.Diagnostic, at time.Time) (map[string]any, error) {
	result := struct {
		Kind        engine.Diagnostic `json:"kind"`
		CollectedAt time.Time         `json:"collectedAt"`
		Pod         *string           `json:"pod"`
		Data        any               `json:"data"`
	}{Kind: diagnostic, CollectedAt: at.UTC(), Data: a.data}
	if a.pod != "" {
		result.Pod = &a.pod
	}
	document, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	var content map[string]any
	return content, json.Unmarshal(document, &content)
}
