package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
)

func TestDerive(t *testing.T) {
	settings := instancespec.DefaultEnvironmentSettings()
	settings.KeyVault = &instancespec.KeyVaultSettings{SecretNamePrefix: "nanaki-"}
	redis := derive(instancespectest.RedisSpec(), settings)
	assert.Equal(t, &Derived{
		CPUMillis: settings.Redis.CPURequestMillis, MemoryMb: 4096,
		MaxMemoryMb: instancespec.RedisMaxMemoryMb(4096, settings.Redis.MaxMemoryPercent), StorageGb: new(8), Pods: 3,
		ProxyPods: settings.Redis.ProxyReplicas, MergePolicy: settings.MergePolicy, Namespace: "redis",
		KeyVaultSecretName: new("nanaki-orders-cache"), Primary: "orders-cache-haproxy.redis.svc.cluster.local:6379",
		ReadOnly: new("orders-cache-haproxy.redis.svc.cluster.local:6380"),
	}, redis)

	settings.KeyVault, settings.TLS = nil, &instancespec.TLSSettings{ClusterDomain: "corp.local"}
	dragonfly := derive(instancespectest.DragonflySpec(), settings)
	assert.Equal(t, &Derived{
		CPUMillis: 4000, MemoryMb: 8192, MaxMemoryMb: 6553, StorageGb: new(16), Pods: 2, VCPUs: 8, MergePolicy: settings.MergePolicy,
		Namespace: "dragonfly", Primary: "session-store.dragonfly.svc.corp.local:6379",
	}, dragonfly)
	assert.Nil(t, derive(instancespec.InstanceSpec{Engine: instancespec.EngineRedis}, settings))
}

func TestConsequences(t *testing.T) {
	codes := func(before, after instancespec.InstanceSpec, isEdited bool) []string {
		found := []string{}
		for _, consequence := range consequences(before, after, isEdited) {
			found = append(found, consequence.Code)
		}
		return found
	}
	for name, test := range map[string]struct {
		change func(spec *instancespec.InstanceSpec)
		redis  []string
		dfly   []string
	}{
		"nothing":  {func(*instancespec.InstanceSpec) {}, []string{}, []string{}},
		"version":  {func(s *instancespec.InstanceSpec) { s.Version = "9.0.0" }, []string{"rolling_restart"}, []string{"rolling_restart"}},
		"config":   {func(s *instancespec.InstanceSpec) { s.Config = nil }, []string{"rolling_restart"}, []string{"rolling_restart"}},
		"replicas": {func(s *instancespec.InstanceSpec) { s.Replicas = 5 }, []string{"rolling_restart"}, []string{}},
		"TLS": {
			func(s *instancespec.InstanceSpec) { s.TLS = true }, []string{"tls_protocol_change"}, []string{"rolling_restart", "tls_protocol_change"},
		},
		"team": {func(s *instancespec.InstanceSpec) { s.Team = "other" }, []string{"ownership_restart"}, []string{"ownership_restart"}},
	} {
		redis, dragonfly := instancespectest.RedisSpec(), instancespectest.DragonflySpec()
		test.change(&redis)
		test.change(&dragonfly)
		assert.Equal(t, test.redis, codes(instancespectest.RedisSpec(), redis, false), name)
		assert.Equal(t, test.dfly, codes(instancespectest.DragonflySpec(), dragonfly, false), name)
	}

	larger := instancespectest.RedisSpec()
	redis := *larger.Redis
	redis.StorageGb = 16
	larger.Redis = &redis
	assert.Equal(t, []string{"storage_expansion", "manual_edits_overwritten"}, codes(instancespectest.RedisSpec(), larger, true))
	before, after := instancespectest.DragonflySpec(), instancespectest.DragonflySpec()
	before.Replicas = 1
	after.Dragonfly.Shards = 8
	assert.Equal(t, []string{"rolling_restart", "downtime_single_replica"}, codes(before, after, false))
}
