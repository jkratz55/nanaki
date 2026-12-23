package operations

import (
	"encoding/json"
	"maps"
	"slices"

	"google.golang.org/protobuf/types/known/structpb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

const maxDatabase = 15

// Params are the parameters of an operation, in the form in which the database and the API
// have them. Which of them apply depends on the kind of the operation.
type Params struct {
	DB         *int              `json:"db,omitempty"`
	Diagnostic engine.Diagnostic `json:"diagnostic,omitempty"`
	engine.DiagnosticParams
	// RecipientPublicKey is what the Agent seals credentials with. The Portal sets it.
	RecipientPublicKey []byte `json:"recipientPublicKey,omitempty"`
}

// encode returns the parameters as JSON, if they are possible for the kind of operation.
func (p Params) encode(kind engine.Operation) ([]byte, error) {
	document, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	var given map[string]any
	if err := json.Unmarshal(document, &given); err != nil {
		return nil, err
	}
	var wrong []instancespec.FieldError
	for _, name := range slices.Sorted(maps.Keys(given)) {
		if kind != kindOf(name) {
			wrong = append(wrong, instancespec.FieldError{
				Field: "params." + name, Code: problem.FieldInvalid, Message: "does not apply to this kind of operation",
			})
		}
	}
	if kind == engine.OperationDiagnostic {
		wrong = append(wrong, p.checkDiagnostic()...)
	}
	if len(wrong) == 0 && p.DB != nil && (*p.DB < 0 || *p.DB > maxDatabase) {
		wrong = append(wrong, instancespec.FieldError{Field: "params.db", Code: problem.FieldInvalid, Message: "must be from 0 to 15"})
	}
	if len(wrong) > 0 {
		return nil, problem.Invalid(wrong...)
	}
	return document, nil
}

// kindOf returns the kind of operation that a parameter is for.
func kindOf(param string) engine.Operation {
	switch param {
	case "db":
		return engine.OperationFlush
	case "recipientPublicKey":
		return engine.OperationRevealCredentials
	default:
		return engine.OperationDiagnostic
	}
}

func (p Params) checkDiagnostic() []instancespec.FieldError {
	if p.Diagnostic == "" {
		return []instancespec.FieldError{{Field: "params.diagnostic", Code: problem.FieldRequired, Message: "is required"}}
	}
	var wrong []instancespec.FieldError
	for _, found := range p.Check(p.Diagnostic) {
		code := problem.FieldInvalid
		if found.IsMissing {
			code = problem.FieldRequired
		}
		wrong = append(wrong, instancespec.FieldError{Field: "params." + found.Name, Code: code, Message: found.Message})
	}
	return wrong
}

// newDiagnosticCommand returns the command for the parameters of a diagnostic.
func newDiagnosticCommand(p Params) (*agentpb.DiagnosticCommand, error) {
	others := p.DiagnosticParams
	others.Pod = "" // It has a field of its own.
	document, err := json.Marshal(others)
	if err != nil {
		return nil, err
	}
	params := &structpb.Struct{}
	if err := params.UnmarshalJSON(document); err != nil {
		return nil, err
	}
	return &agentpb.DiagnosticCommand{Kind: string(p.Diagnostic), Pod: p.Pod, Params: params}, nil
}
