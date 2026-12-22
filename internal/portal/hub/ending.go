package hub

import (
	"google.golang.org/grpc/codes"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

// ending is why the Portal ends a session. It is an error, so that it can come out of
// any of the functions that a session consists of.
type ending struct {
	goodbye agentpb.Goodbye_Reason // unspecified if there is no message for this case
	code    codes.Code
	message string
}

// Endings that the protocol has a message for.
var (
	endSuperseded = &ending{
		agentpb.Goodbye_REASON_SUPERSEDED, codes.Aborted, "another Agent has connected for this cluster",
	}
	endRevoked = &ending{
		agentpb.Goodbye_REASON_TOKEN_REVOKED, codes.Unauthenticated, "the cluster token was revoked",
	}
	endShuttingDown = &ending{
		agentpb.Goodbye_REASON_SHUTTING_DOWN, codes.Unavailable, "this replica of the Portal is shutting down",
	}
	endUnsupported = &ending{
		agentpb.Goodbye_REASON_UNSUPPORTED_PROTOCOL, codes.FailedPrecondition, "this Portal supports only version 1 of the protocol",
	}
)

// Endings of Agents that do not behave.
var (
	endSilent  = &ending{code: codes.DeadlineExceeded, message: "the Agent has been silent for too long"}
	endNoHello = &ending{code: codes.InvalidArgument, message: "the first message must be Hello, and there must be only one"}

	endBadSnapshots = &ending{code: codes.DataLoss, message: "several snapshots in a row were incomplete"}
)

// Error returns the explanation.
func (e *ending) Error() string {
	return e.message
}
