package commands

import (
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

func TestSentinelSource_Ask(t *testing.T) {
	address := enginetest.StartSentinel(t, 1)
	s := newTestServers(t, address)
	target := &s.resolver.(*fakeResolver).access
	target.SentinelPort, target.Port, target.MasterGroup = target.Port, 1, "mymaster"
	target.Pods = append([]access.PodTarget{{Name: testReplica, IP: "127.0.0.1.invalid"}}, target.Pods...)
	d := &diagnoser{others: map[engine.Diagnostic]source{engine.DiagnosticSentinel: sentinelSource{servers: s}}}
	instance := newTestInstance(agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE)

	data, err := diagnose(t, d, instance, engine.DiagnosticSentinel, "", nil)
	require.NoError(t, err, "the first pod does not answer, but the second does")
	assert.Equal(t, "mymaster", data["master"].(map[string]any)["name"])
	assert.Equal(t, []any{}, data["replicas"])
	assert.Equal(t, []any{}, data["sentinels"])

	target.Pods = target.Pods[:1]
	_, err = diagnose(t, d, instance, engine.DiagnosticSentinel, "", nil)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_ENGINE_UNREACHABLE, codeOf(t, err))
	target.Pods = nil
	_, err = diagnose(t, d, instance, engine.DiagnosticSentinel, "", nil)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_ENGINE_UNREACHABLE, codeOf(t, err))
	assert.NotContains(t, err.Error(), "does not answer")

	protected := redis.NewClient(&redis.Options{Addr: address})
	defer func() { _ = protected.Close() }()
	require.NoError(t, protected.Do(t.Context(), "ACL", "SETUSER", "default", "resetpass", ">x").Err())
	target.Pods = newTestServers(t, address).resolver.(*fakeResolver).access.Pods
	_, err = diagnose(t, d, instance, engine.DiagnosticSentinel, "", nil)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_AUTH_FAILED, codeOf(t, err))
	assert.Contains(t, err.Error(), "Sentinels")
}
