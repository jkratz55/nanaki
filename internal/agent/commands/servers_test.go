package commands

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
)

const testMaster = "orders-server-1"

type fakeResolver struct {
	access   access.Access
	password secret.Value
	version  int64
	err      error
}

func (r *fakeResolver) Resolve(context.Context, *agentpb.Instance) (access.Access, error) {
	return r.access, r.err
}

func (r *fakeResolver) Password(context.Context, *agentpb.Instance) (secret.Value, int64, error) {
	return r.password, r.version, r.err
}

// newTestServers returns the servers of an instance whose master has the address.
func newTestServers(t *testing.T, address string, passwords ...string) servers {
	t.Helper()
	host, port, err := net.SplitHostPort(address)
	require.NoError(t, err)
	number, err := strconv.Atoi(port)
	require.NoError(t, err)
	master := access.PodTarget{Name: testMaster, IP: host, Ordinal: 1}
	target := access.Access{Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, Port: number, Pods: []access.PodTarget{master}}
	if len(passwords) > 0 {
		target.Password = secret.New(passwords[0])
	}
	s := newServers(&fakeResolver{access: target})
	s.askRoles = func(context.Context, access.Access, time.Duration) access.Roles { return access.Roles{Master: &master} }
	return s
}

func TestServers_FindMaster_BelievesTheDragonflyOperator(t *testing.T) {
	s := newServers(nil)
	target := access.Access{Kind: agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY, Pods: []access.PodTarget{
		{Name: "sessions-0", Role: agentpb.Role_ROLE_REPLICA}, {Name: "sessions-1", Role: agentpb.Role_ROLE_MASTER},
	}}
	assert.Equal(t, "sessions-1", s.findMaster(t.Context(), target).Name)
	target.Pods = target.Pods[:1]
	assert.Nil(t, s.findMaster(t.Context(), target))
}

func TestExplainServer_KnowsRepliesItDoesNotUnderstand(t *testing.T) {
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_INTERNAL, explainServer(redisconn.ErrUnexpectedReply).code)
}
