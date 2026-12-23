package operations

import (
	"encoding/json"
	"maps"
	"slices"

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
	Pod        string            `json:"pod,omitempty"`
	Count      *int              `json:"count,omitempty"`
	Event      string            `json:"event,omitempty"`
	Container  string            `json:"container,omitempty"`
	TailLines  *int              `json:"tailLines,omitempty"`
	Previous   *bool             `json:"previous,omitempty"`
}

// allowedParams lists the parameters of each kind of operation. Diagnostics come with WP-51.
var allowedParams = map[engine.Operation][]string{
	engine.OperationFlush: {"db"},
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
		if !slices.Contains(allowedParams[kind], name) {
			wrong = append(wrong, instancespec.FieldError{
				Field: "params." + name, Code: problem.FieldInvalid, Message: "does not apply to this kind of operation",
			})
		}
	}
	if len(wrong) == 0 && p.DB != nil && (*p.DB < 0 || *p.DB > maxDatabase) {
		wrong = append(wrong, instancespec.FieldError{Field: "params.db", Code: problem.FieldInvalid, Message: "must be from 0 to 15"})
	}
	if len(wrong) > 0 {
		return nil, problem.Invalid(wrong...)
	}
	return document, nil
}
