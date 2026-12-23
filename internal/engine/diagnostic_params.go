package engine

import (
	"fmt"
	"slices"
)

// Limits of the parameters of diagnostics, which are also in the API's contract.
const (
	maxSlowlogEntries  = 128
	maxLogLines        = 1000
	maxPodLength       = 253
	maxEventLength     = 100
	maxContainerLength = 63
)

// DiagnosticParams are the parameters of a diagnostic, in the form in which the API, the
// database and the commands to Agents have them. What is not given has its zero value.
type DiagnosticParams struct {
	Pod       string `json:"pod,omitempty"`
	Count     *int   `json:"count,omitempty"`
	Event     string `json:"event,omitempty"`
	Container string `json:"container,omitempty"`
	TailLines *int   `json:"tailLines,omitempty"`
	Previous  *bool  `json:"previous,omitempty"`
}

// ParamError says what is wrong with a parameter.
type ParamError struct {
	Name      string // in JSON
	Message   string // for the user, to follow the name
	IsMissing bool
}

// Error returns the name and the message.
func (e ParamError) Error() string { return e.Name + " " + e.Message }

// diagnosticParams lists the parameters that apply to each diagnostic.
var diagnosticParams = map[Diagnostic][]string{
	DiagnosticInfo:         {"pod"},
	DiagnosticSlowlog:      {"pod", "count"},
	DiagnosticLatency:      {"pod", "event"},
	DiagnosticMemoryStats:  {"pod"},
	DiagnosticMemoryDoctor: {"pod"},
	DiagnosticClientList:   {"pod"},
	DiagnosticConfig:       {"pod"},
	DiagnosticLogs:         {"pod", "container", "tailLines", "previous"},
}

// Check returns what is wrong with the parameters of a diagnostic.
func (p DiagnosticParams) Check(diagnostic Diagnostic) []ParamError {
	var wrong []ParamError
	check := func(name string, isGiven, isValid bool, rule string) {
		switch {
		case !isGiven:
		case !slices.Contains(diagnosticParams[diagnostic], name):
			wrong = append(wrong, ParamError{Name: name, Message: "does not apply to this diagnostic"})
		case !isValid:
			wrong = append(wrong, ParamError{Name: name, Message: rule})
		}
	}
	text := func(name, value string, limit int) {
		check(name, value != "", len(value) <= limit, fmt.Sprintf("must not be longer than %d characters", limit))
	}
	number := func(name string, value *int, limit int) {
		check(name, value != nil, value != nil && *value >= 1 && *value <= limit, fmt.Sprintf("must be from 1 to %d", limit))
	}
	text("pod", p.Pod, maxPodLength)
	number("count", p.Count, maxSlowlogEntries)
	text("event", p.Event, maxEventLength)
	text("container", p.Container, maxContainerLength)
	number("tailLines", p.TailLines, maxLogLines)
	check("previous", p.Previous != nil, true, "")
	if diagnostic == DiagnosticLogs && p.Pod == "" {
		wrong = append(wrong, ParamError{Name: "pod", Message: "is required", IsMissing: true})
	}
	return wrong
}
