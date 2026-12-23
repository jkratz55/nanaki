package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

func TestPingSource_Ask(t *testing.T) {
	s := newTestServers(t, enginetest.StartRedis(t, "--requirepass", testPassword), testPassword)
	d := &diagnoser{others: map[engine.Diagnostic]source{engine.DiagnosticPing: pingSource{servers: s}}}
	instance := newTestInstance(agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE)
	instance.Pods = append(instance.Pods, &agentpb.PodInfo{Name: "orders-server-2", Component: agentpb.Component_COMPONENT_ENGINE})
	target := &s.resolver.(*fakeResolver).access
	target.Pods = append(target.Pods, access.PodTarget{Name: "orders-server-2", IP: "127.0.0.1.invalid"})

	data, err := diagnose(t, d, instance, engine.DiagnosticPing, "", nil)
	require.NoError(t, err)
	pods := data["pods"].([]any)
	require.Len(t, pods, 3, "a proxy is no server")
	assert.Equal(t, map[string]any{"pod": testReplica, "role": "", "reachable": false, "latencyMicros": nil}, pods[0], "it has no address")
	assert.Equal(t, "orders-server-2", pods[2].(map[string]any)["pod"])
	assert.Equal(t, false, pods[2].(map[string]any)["reachable"])
	master := pods[1].(map[string]any)
	assert.Equal(t, testMaster, master["pod"])
	assert.Equal(t, "master", master["role"])
	assert.Equal(t, true, master["reachable"])
	assert.Greater(t, master["latencyMicros"], 0.0)

	instance.Pods = nil
	data, err = diagnose(t, d, instance, engine.DiagnosticPing, "", nil)
	require.NoError(t, err)
	assert.Empty(t, data["pods"])
}
