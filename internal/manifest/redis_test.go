package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/instancespec"
)

func TestRedisNetworkPolicy_SaysThatItIsOff(t *testing.T) {
	settings := instancespec.DefaultEnvironmentSettings().NetworkPolicy
	assert.Equal(t, &v1alpha1.NetworkPolicySpec{Enabled: true, MonitoringNamespaces: []string{"monitoring"}}, redisNetworkPolicy(settings))

	settings.Enabled = false
	assert.Equal(t, &v1alpha1.NetworkPolicySpec{}, redisNetworkPolicy(settings))
	in := minimal(instancespec.EngineRedis)
	in.env.NetworkPolicy = settings
	assert.Contains(t, string(mustRender(t, in)), "networkPolicy:\n    enabled: false\n")
}

func TestRedisScheduling(t *testing.T) {
	assert.Nil(t, redisScheduling(instancespec.SchedulingSettings{NodeSelector: map[string]string{}}))
	full := full(instancespec.EngineRedis).env.Scheduling
	assert.NotNil(t, redisScheduling(instancespec.SchedulingSettings{NodeSelector: full.NodeSelector}))
	assert.NotNil(t, redisScheduling(instancespec.SchedulingSettings{Tolerations: full.Tolerations}))
}
