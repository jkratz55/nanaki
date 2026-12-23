package commands

import (
	"context"
	"errors"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

// failure is why a command did not succeed. Its message is for the user, so it contains
// no secret.
type failure struct {
	code    agentpb.CommandResult_ErrorCode
	message string
	// isRejection says that nothing was attempted.
	isRejection bool
}

// Error returns the message.
func (f *failure) Error() string { return f.message }

func newFailure(code agentpb.CommandResult_ErrorCode, format string, arguments ...any) *failure {
	return &failure{code: code, message: fmt.Sprintf(format, arguments...)}
}

func newRejection(code agentpb.CommandResult_ErrorCode, format string, arguments ...any) *failure {
	return &failure{code: code, message: fmt.Sprintf(format, arguments...), isRejection: true}
}

// newKubernetesFailure explains an error of the API server, unless it is a failure already.
func newKubernetesFailure(err error) *failure {
	if known, ok := errors.AsType[*failure](err); ok {
		return known
	}
	if apierrors.IsNotFound(err) {
		return newFailure(agentpb.CommandResult_ERROR_CODE_NOT_FOUND, "The instance does not exist any more.")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newFailure(agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, "Kubernetes has not answered in time.")
	}
	return newFailure(agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, "Kubernetes has refused: %v", err)
}

// asFailure returns the failure for any error. An unexpected one is only for the log.
func asFailure(err error) *failure {
	if known, ok := errors.AsType[*failure](err); ok {
		return known
	}
	return newFailure(agentpb.CommandResult_ERROR_CODE_INTERNAL, "Something went wrong in the Agent. Its log says what.")
}
