package hub

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

func TestCheckHello(t *testing.T) {
	tests := []struct {
		name   string
		change func(*agentpb.Hello)
		want   codes.Code
	}{
		{"good", func(*agentpb.Hello) {}, codes.OK},
		{"no capabilities", func(h *agentpb.Hello) { h.Capabilities = nil }, codes.OK},
		{"another cluster", func(h *agentpb.Hello) { h.ClusterName = "prod-west" }, codes.PermissionDenied},
		{"another cluster and version", func(h *agentpb.Hello) { h.ClusterName, h.ProtocolVersion = "", 2 }, codes.PermissionDenied},
		{"no version", func(h *agentpb.Hello) { h.ProtocolVersion = 0 }, codes.FailedPrecondition},
		{"newer version", func(h *agentpb.Hello) { h.ProtocolVersion = 2 }, codes.FailedPrecondition},
		{"no session ID", func(h *agentpb.Hello) { h.SessionId = "" }, codes.InvalidArgument},
		{"NUL in a version", func(h *agentpb.Hello) { h.AgentVersion = "1\x00" }, codes.InvalidArgument},
		{"long version", func(h *agentpb.Hello) { h.KubernetesVersion = strings.Repeat("1", 254) }, codes.InvalidArgument},
		{"NUL in a namespace", func(h *agentpb.Hello) { h.Capabilities.WatchNamespaces = []string{"redis\x00"} }, codes.InvalidArgument},
		{"too many namespaces", func(h *agentpb.Hello) {
			h.Capabilities.WatchNamespaces = slices.Repeat([]string{"redis"}, 1001)
		}, codes.InvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hello := &agentpb.Hello{
				ProtocolVersion: 1, ClusterName: "prod-east", SessionId: uuid.NewString(), AgentVersion: "1.0", KubernetesVersion: "v1.37.0",
				Capabilities: &agentpb.AgentCapabilities{WatchNamespaces: []string{"redis"}},
			}
			tt.change(hello)
			err := checkHello(hello, "prod-east")
			if tt.want == codes.OK {
				assert.NoError(t, err)
				return
			}
			var end *ending
			require.ErrorAs(t, err, &end)
			assert.Equal(t, tt.want, end.code)
		})
	}
}
