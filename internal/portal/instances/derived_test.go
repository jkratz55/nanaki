package instances

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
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
		for _, consequence := range consequences(before, after, isEdited, false) {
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

// The only copy of the data may be in the memory of the pod that is replaced.
func TestConsequencesOf_DataLoss(t *testing.T) {
	spec := func(replicas int, change func(*instancespec.InstanceSpec)) *instancespec.InstanceSpec {
		spec := instancespectest.DragonflySpec()
		spec.Replicas = replicas
		options := *spec.Dragonfly
		options.Snapshot = nil
		spec.Dragonfly = &options
		change(&spec)
		return &spec
	}
	same := func(*instancespec.InstanceSpec) {}
	larger := func(s *instancespec.InstanceSpec) { s.MemoryMb *= 2 }
	saved := func(s *instancespec.InstanceSpec) {
		s.Dragonfly.Snapshot = &instancespec.SnapshotOptions{StorageGb: 8, StorageClassName: "standard"}
	}
	redis, largerRedis := instancespectest.RedisSpec(), instancespectest.RedisSpec()
	redis.Replicas, largerRedis.Replicas, largerRedis.MemoryMb = 1, 1, 8192
	for name, tt := range map[string]struct {
		change dbgen.ChangeRequest
		want   []string
	}{
		"memory":      {dbgen.ChangeRequest{SpecBefore: spec(1, same), SpecAfter: spec(1, larger)}, []string{"rolling_restart", "downtime_single_replica", "data_loss"}},
		"team":        {dbgen.ChangeRequest{SpecBefore: spec(1, same), SpecAfter: spec(1, func(s *instancespec.InstanceSpec) { s.Team = "other" })}, []string{"ownership_restart", "downtime_single_replica", "data_loss"}},
		"also larger": {dbgen.ChangeRequest{SpecBefore: spec(1, same), SpecAfter: spec(2, larger)}, []string{"rolling_restart", "downtime_single_replica", "data_loss"}},
		"replica":     {dbgen.ChangeRequest{SpecBefore: spec(1, same), SpecAfter: spec(2, same)}, []string{}},
		"two pods":    {dbgen.ChangeRequest{SpecBefore: spec(2, same), SpecAfter: spec(2, larger)}, []string{"rolling_restart"}},
		"snapshots":   {dbgen.ChangeRequest{SpecBefore: spec(1, saved), SpecAfter: spec(1, func(s *instancespec.InstanceSpec) { saved(s); larger(s) })}, []string{"rolling_restart", "downtime_single_replica"}},
		"Redis":       {dbgen.ChangeRequest{SpecBefore: &redis, SpecAfter: &largerRedis}, []string{"rolling_restart", "downtime_single_replica"}},
		"settings":    {dbgen.ChangeRequest{SpecBefore: spec(1, same), SpecAfter: spec(1, same)}, []string{"data_loss", "settings_applied"}},
		"edits": {
			dbgen.ChangeRequest{SpecBefore: spec(1, same), SpecAfter: spec(1, same), OverwriteManualEdits: true}, []string{"data_loss", "manual_edits_overwritten"},
		},
	} {
		tt.change.Type = TypeUpdate
		codes := []string{}
		for _, consequence := range ConsequencesOf(tt.change) {
			codes = append(codes, consequence.Code)
		}
		assert.Equal(t, tt.want, codes, name)
	}
	assert.Empty(t, ConsequencesOf(dbgen.ChangeRequest{Type: TypeCreate, SpecAfter: spec(1, same)}))
	assert.Empty(t, ConsequencesOf(dbgen.ChangeRequest{Type: TypeDelete, SpecBefore: spec(1, same)}))
}
