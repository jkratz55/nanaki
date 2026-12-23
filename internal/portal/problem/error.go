package problem

import (
	"fmt"
	"strings"

	"github.com/jkratz55/nanaki/internal/instancespec"
)

// Code says what kind of problem it is. The codes are those of the API.
type Code string

// Codes.
const (
	CodeNotFound     Code = "not_found"
	CodeNameTaken    Code = "name_taken"
	CodeInvalidState Code = "invalid_state"
	CodeInvalid      Code = "validation_failed"

	CodeChangeInProgress     Code = "change_in_progress"
	CodeOperationInProgress  Code = "operation_in_progress"
	CodeClusterOffline       Code = "cluster_offline"
	CodeManifestDrift        Code = "manifest_drift"
	CodeNotManaged           Code = "not_managed"
	CodeConfirmationMismatch Code = "confirmation_mismatch"
	CodeNoSuchDiagnostic     Code = "diagnostic_not_supported"
	CodeLicenceExceeded      Code = "dragonfly_vcpu_limit_exceeded"
	CodeNoCredentials        Code = "no_credentials"
	CodeAgentFailed          Code = "agent_operation_failed"
	CodeOperationTimedOut    Code = "operation_timed_out"
	CodePreconditionRequired Code = "precondition_required"
	CodePreconditionFailed   Code = "precondition_failed"
)

// Codes of field errors, in addition to those of package instancespec.
const (
	FieldRequired       instancespec.Code = "required"
	FieldInvalid        instancespec.Code = "invalid_value"
	FieldTooLong        instancespec.Code = "too_long"
	FieldUnknownCluster instancespec.Code = "unknown_cluster"
	FieldDuplicate      instancespec.Code = "duplicate"
)

// Error is a problem. Its message is written for the user.
type Error struct {
	Code    Code
	Message string
	Fields  []instancespec.FieldError // only for CodeInvalid
	// AgentCode is what the Agent calls the problem. Only for CodeAgentFailed.
	AgentCode string
}

// Error returns the message, and what is wrong with each field.
func (e *Error) Error() string {
	lines := []string{e.Message}
	for _, field := range e.Fields {
		lines = append(lines, "  "+field.Error())
	}
	return strings.Join(lines, "\n")
}

// New returns an Error without fields.
func New(code Code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// NotFound returns the Error for something that does not exist, such as "team".
func NotFound(what string) error {
	return &Error{Code: CodeNotFound, Message: fmt.Sprintf("This %s does not exist.", what)}
}

// NameTaken returns the Error for a name, or another key, that is in use.
func NameTaken(what, name string) error {
	return &Error{Code: CodeNameTaken, Message: fmt.Sprintf("There is already a %s %q.", what, name)}
}

// InvalidState returns the Error for something that is not possible as things are.
func InvalidState(message string) error {
	return &Error{Code: CodeInvalidState, Message: message}
}

// Invalid returns the Error for a request with invalid fields.
func Invalid(fields ...instancespec.FieldError) error {
	return &Error{Code: CodeInvalid, Message: "The request is invalid.", Fields: fields}
}
