package e2e

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/test/e2e/stack"
)

const (
	monitoring       = "monitoring"
	nanakiSystem     = "nanaki-system"
	dragonflySystem  = "dragonfly-operator-system"
	portRedis        = 6379
	portReadOnly     = 6380
	portSentinel     = 26379
	portAdmin        = 9999 // of Dragonfly, also for metrics
	portExporter     = 9121 // of Redis
	portProxyMetrics = 9101
)

// TestNetworkPolicy covers the suite "Network policy". Beforehand, it changes the environment
// while no other test runs.
func TestNetworkPolicy(t *testing.T) {
	s := stack.Use(t)
	restore := s.ChangeSettings(t, func(settings map[string]any) {
		policy, isMap := settings["networkPolicy"].(map[string]any)
		require.True(t, isMap)
		policy["monitoringNamespaces"] = []string{}
	})
	redis, dragonfly := s.Provision(t, stack.NewRedis("walled")), s.Provision(t, stack.NewDragonfly("walled-dragon", 1))
	for _, instance := range []*stack.Instance{redis, dragonfly} {
		// By then, the policies are written.
		s.AwaitChange(t, instance.Creation, apiclient.ChangeRequestStatusApplied)
	}
	restore()
	t.Parallel()
	redis.AwaitReady(t)
	dragonfly.AwaitReady(t)

	server, proxy, dragon := anyAddress(t, redis.Pods(t)), anyAddress(t, redis.Proxies(t)), anyAddress(t, dragonfly.Pods(t))
	proxyService := naming.RedisProxy(redis.Name) + ".redis.svc.cluster.local"
	dragonflyService := dragonfly.Name + ".dragonfly.svc.cluster.local"
	expect := func(isAllowed bool, namespace, host string, ports ...int) {
		t.Helper()
		for _, port := range ports {
			canReach, err := s.CanReach(t.Context(), namespace, host, port)
			require.NoError(t, err)
			assert.Equal(t, isAllowed, canReach, "from %s to %s:%d", namespace, host, port)
		}
	}
	for _, namespace := range []string{stack.Applications, monitoring} {
		expect(true, namespace, proxyService, portRedis, portReadOnly)
		expect(true, namespace, dragonflyService, portRedis)
		expect(false, namespace, server, portRedis, portSentinel, portExporter)
		expect(false, namespace, proxy, portProxyMetrics)
		expect(false, namespace, dragon, portAdmin)
	}
	expect(true, nanakiSystem, server, portRedis, portSentinel)
	expect(true, nanakiSystem, dragon, portAdmin)
	expect(true, dragonflySystem, dragon, portAdmin)

	// The next change takes over the settings of the environment as they are now, with which the
	// namespace for monitoring may read metrics.
	// With more memory, Redis would need a larger volume, which kind cannot provide.
	sizes := map[*stack.Instance]int{redis: 512, dragonfly: 768}
	for instance, memory := range sizes {
		change := instance.Update(t, apiclient.UpdateInstanceRequest{MemoryMb: &memory, AcknowledgeDataLoss: new(true)})
		s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusApplied)
	}
	for instance, memory := range sizes {
		instance.AwaitReady(t, hasMemory(memory))
	}
	server, proxy, dragon = anyAddress(t, redis.Pods(t)), anyAddress(t, redis.Proxies(t)), anyAddress(t, dragonfly.Pods(t))
	expect(true, monitoring, server, portExporter)
	expect(true, monitoring, proxy, portProxyMetrics)
	expect(true, monitoring, dragon, portAdmin)
	expect(false, monitoring, server, portRedis, portSentinel)
	expect(false, stack.Applications, server, portExporter)
	expect(false, stack.Applications, proxy, portProxyMetrics)
	expect(false, stack.Applications, dragon, portAdmin)
}

// hasMemory is a condition for AwaitReady: the Agent has seen the new size.
func hasMemory(mib int) func(apiclient.InstanceDetail) error {
	return func(instance apiclient.InstanceDetail) error {
		for _, pod := range instance.Pods {
			if !pod.UpToDate {
				return fmt.Errorf("%s is outdated", pod.Name)
			}
		}
		if instance.MemoryMb != mib {
			return fmt.Errorf("it has %d MiB", instance.MemoryMb)
		}
		return nil
	}
}
