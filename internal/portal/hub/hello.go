package hub

import (
	"strings"
	"unicode"

	"google.golang.org/grpc/codes"

	"github.com/google/uuid"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

const (
	protocolVersion = 1
	maxTextLength   = 253 // of a namespace's name, and more than enough for a version
	maxNamespaces   = 1000
)

// checkHello returns why an Agent cannot be accepted, or nil (SPEC §12.2).
func checkHello(hello *agentpb.Hello, clusterName string) error {
	if hello.GetClusterName() != clusterName {
		return &ending{code: codes.PermissionDenied, message: "the token does not belong to the cluster in the Agent's configuration"}
	}
	if hello.GetProtocolVersion() != protocolVersion {
		return endUnsupported
	}
	namespaces := hello.GetCapabilities().GetWatchNamespaces()
	ok := uuid.Validate(hello.GetSessionId()) == nil && len(namespaces) <= maxNamespaces
	for _, text := range append([]string{hello.GetAgentVersion(), hello.GetKubernetesVersion()}, namespaces...) {
		// PostgreSQL would not accept everything that Protocol Buffers do.
		ok = ok && len(text) <= maxTextLength && !strings.ContainsFunc(text, unicode.IsControl)
	}
	if !ok {
		return &ending{code: codes.InvalidArgument, message: "Hello is malformed"}
	}
	return nil
}
