package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestInstanceView_Unmanaged(t *testing.T) {
	r := start(t)
	cluster := r.create(t, "/admin/clusters", object{"name": "prod", "displayName": "Production"})
	at := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	stamp := timestamppb.New(at)
	r.record(t, cluster, &agentpb.Instance{
		Ref: &agentpb.InstanceRef{Kind: redisRelease, Name: "cache"}, Phase: agentpb.Phase_PHASE_DEGRADED, Message: "2/3 pods ready",
		Version: "8.2.1", DesiredReplicas: 3, ReadyReplicas: 2, MemoryBytes: 1 << 30, StorageBytes: 10<<30 - 1,
		Endpoints: &agentpb.Endpoints{
			PrimaryHost: "p", PrimaryPort: 6379, ReadOnlyHost: "r", ReadOnlyPort: 6380, SentinelHost: "s", SentinelPort: 26379,
			SentinelMasterGroup: "mymaster", Tls: true, CaPem: "CA", CertificateNotAfter: stamp,
		},
		Credentials: &agentpb.CredentialsInfo{
			AuthEnabled: true, PasswordVersion: 3, RotationPhase: "Overlap", RotationFinalizeAfter: stamp, LastRotatedAt: stamp,
			KeyVaultConfigured: true, KeyVaultSecretName: "nanaki-cache", KeyVaultMessage: "no access",
		},
		Pods: []*agentpb.PodInfo{
			{
				Name: "cache-server-0", Component: agentpb.Component_COMPONENT_ENGINE, Role: agentpb.Role_ROLE_MASTER, Ready: true,
				Restarts: 2, Node: "n", StartedAt: stamp, Image: "redis:8.2.1", UpToDate: true,
			},
			{Name: "cache-server-1", Role: agentpb.Role_ROLE_REPLICA, WaitingReason: "CrashLoopBackOff"},
			{Name: "cache-haproxy-1", Component: agentpb.Component_COMPONENT_PROXY},
		},
		Conditions: []*agentpb.Condition{
			{Type: "Ready", Status: "False", Reason: "R", Message: "M", LastTransitionTime: stamp}, {Type: "Odd", Status: "Maybe"},
		},
		Rollout: &agentpb.RolloutInfo{InProgress: true, Stalled: true, Step: "x", Message: "y", StartedAt: stamp},
	})
	detail := r.instance(t, "cache")
	assert.Equal(t, apigen.InstanceStatus("degraded"), detail.Status)
	assert.Equal(t, "2/3 pods ready", detail.StatusMessage)
	assert.Equal(t, []int{3, 2, 1024, 10}, []int{detail.Replicas, detail.ReadyReplicas, detail.MemoryMb, *detail.StorageGb})
	assert.True(t, detail.TLS)
	assert.True(t, detail.Stale)
	assert.Nil(t, detail.Environment)
	assert.Nil(t, detail.Team)
	assert.Nil(t, detail.CostCenter)
	assert.Nil(t, detail.Dragonfly)
	assert.Nil(t, detail.DesiredSpec)
	assert.Nil(t, detail.DesiredSpecEtag)
	assert.Equal(t, apigen.InstanceLinks{}, detail.Links)
	want := apigen.InstanceConnection{
		Primary: &apigen.Endpoint{Host: "p", Port: 6379}, ReadOnly: &apigen.Endpoint{Host: "r", Port: 6380},
		Sentinel: &apigen.SentinelEndpoint{Host: "s", Port: 26379, MasterGroup: "mymaster"}, TLS: true, CaPem: new("CA"),
		CertificateNotAfter: &at, AuthEnabled: true,
	}
	want.KeyVault.Configured, want.KeyVault.SecretName, want.KeyVault.Message = true, "nanaki-cache", "no access"
	assert.Equal(t, want, detail.Connection)
	assert.Equal(t, apigen.InstanceCredentials{
		PasswordVersion: 3, RotationPhase: "Overlap", RotationFinalizeAfter: &at, LastRotatedAt: &at,
	}, detail.Credentials)
	assert.Equal(t, []apigen.InstancePod{
		{
			Name: "cache-server-0", Component: "engine", Role: new(apigen.InstancePodRoleMaster), Ready: true, Restarts: 2, Node: "n",
			StartedAt: &at, Image: "redis:8.2.1", UpToDate: true,
		},
		{Name: "cache-server-1", Component: "engine", Role: new(apigen.InstancePodRoleReplica), WaitingReason: "CrashLoopBackOff"},
		{Name: "cache-haproxy-1", Component: "proxy"},
	}, detail.Pods)
	assert.Equal(t, []apigen.InstanceCondition{
		{Type: "Ready", Status: "False", Reason: "R", Message: "M", LastTransitionTime: &at}, {Type: "Odd", Status: "Unknown"},
	}, detail.Conditions)
	assert.Equal(t, apigen.InstanceRollout{InProgress: true, Stalled: true, Step: "x", Message: "y", StartedAt: &at}, detail.Rollout)
	assert.Equal(t, apigen.InstancePermissions{Operate: true, RevealCredentials: true, AssignTeam: true}, detail.Permissions)
}

func TestInstanceView_Managed(t *testing.T) {
	r := start(t)
	cluster := r.create(t, "/admin/clusters", object{"name": "prod", "displayName": "Production"})
	environment := r.create(t, "/admin/environments", object{
		"name": "live", "displayName": "Live", "clusterId": cluster,
		"settings": object{"production": true, "redis": object{"grafanaUrlTemplate": "https://grafana/{{namespace}}?x={{name}}"}},
	})
	center := r.create(t, "/admin/cost-centers", object{"code": "CC-1", "name": "Platform"})
	r.execute(t, `INSERT INTO instances (id, cluster_id, environment_id, cost_center_id, namespace, name, engine, resource_kind, managed,
		status, version, memory_mb, replicas, git_path, git_present, manifest_drift, desired_spec)
		VALUES ('`+uuid.NewString()+`', '`+cluster+`', '`+environment+`', '`+center+`', 'redis', 'orders', 'redis', 'redis_instance', true,
		'requested', '8.2.1', 2048, 3, 'clusters/prod/redis/orders.yaml', true, true,
		'{"specVersion": 1, "engine": "redis", "name": "orders", "environment": "live", "team": "one", "costCenter": "CC-1",
		"version": "8.2.1", "memoryMb": 2048, "replicas": 3, "tls": true, "redis": {"storageGb": 8, "storageClassName": "fast"}}')`)
	r.execute(t, `UPDATE clusters SET connected = true, disconnected_at = now()`)
	detail := r.instance(t, "orders")
	assert.Equal(t, &apigen.InstanceEnvironment{ID: uuid.MustParse(environment), Name: "live", DisplayName: "Live", Production: true}, detail.Environment)
	assert.Equal(t, &apigen.CostCenterRef{ID: uuid.MustParse(center), Code: "CC-1", Name: "Platform"}, detail.CostCenter)
	assert.False(t, detail.Stale)
	assert.Nil(t, detail.Cluster.DisconnectedAt, "it is connected again")
	assert.True(t, detail.TLS)
	assert.True(t, detail.ManifestDrift)
	assert.Equal(t, 8, *detail.StorageGb)
	assert.Equal(t, 0, detail.ReadyReplicas)
	assert.Nil(t, detail.Connection.Primary)
	assert.Empty(t, detail.Pods)
	assert.Equal(t, "clusters/prod/redis/orders.yaml", *detail.GitPath)
	assert.Equal(t, "https://grafana/redis?x=orders", *detail.Links.Grafana)
	require.NotNil(t, detail.DesiredSpec)
	assert.Equal(t, "fast", detail.DesiredSpec.Redis.StorageClassName)
	assert.Len(t, strings.Trim(*detail.DesiredSpecEtag, `"`), 64)
	assert.Equal(t, apigen.InstancePermissions{}, detail.Permissions, "there is a request to wait for")

	var first apigen.InstanceDetail
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/instances/"+detail.ID.String(), nil, &first).status)
	assert.Equal(t, detail.DesiredSpecEtag, first.DesiredSpecEtag)
	r.execute(t, `UPDATE instances SET desired_spec = desired_spec || '{"memoryMb": 4096}'`)
	assert.NotEqual(t, detail.DesiredSpecEtag, r.instance(t, "orders").DesiredSpecEtag)
}

func TestInstanceView_Dragonfly(t *testing.T) {
	view := func(observed *agentpb.Instance, spec *instancespec.DragonflyOptions) *apigen.InstanceDragonfly {
		v := instanceView{observed: observed}
		v.Instance.Engine = instancespec.EngineDragonfly
		if spec != nil {
			v.Instance.DesiredSpec = &instancespec.InstanceSpec{Dragonfly: spec}
		}
		assert.Nil(t, v.storageGb())
		return v.dragonfly()
	}
	assert.Equal(t, &apigen.InstanceDragonfly{Shards: 2}, view(&agentpb.Instance{Shards: 2}, nil))
	assert.Equal(t, &apigen.InstanceDragonfly{SnapshotCron: new(""), SnapshotStorageGb: new(16), TieringStorageGb: new(1)},
		view(&agentpb.Instance{StorageBytes: 16 << 30, TieringStorageBytes: 1}, nil))
	assert.Equal(t, &apigen.InstanceDragonfly{SnapshotCron: new("0 * * * *")}, view(&agentpb.Instance{SnapshotCron: "0 * * * *"}, nil))
	assert.Equal(t, &apigen.InstanceDragonfly{Shards: 4}, view(&agentpb.Instance{Shards: 2}, &instancespec.DragonflyOptions{Shards: 4}))
	assert.Equal(t, &apigen.InstanceDragonfly{Shards: 4, SnapshotCron: new(""), SnapshotStorageGb: new(8), TieringStorageGb: new(9)},
		view(nil, &instancespec.DragonflyOptions{
			Shards: 4, Snapshot: &instancespec.SnapshotOptions{StorageGb: 8}, Tiering: &instancespec.TieringOptions{StorageGb: 9},
		}))
}

func TestInstanceView_Permissions(t *testing.T) {
	everything := func(authz.Action) bool { return true }
	withPassword := &agentpb.Instance{Credentials: &agentpb.CredentialsInfo{AuthEnabled: true}}
	for name, test := range map[string]struct {
		managed  bool
		status   string
		observed *agentpb.Instance
		want     apigen.InstancePermissions
	}{
		"managed": {true, "ready", withPassword, apigen.InstancePermissions{
			Update: true, Delete: true, Operate: true, RevealCredentials: true, RotateCredentials: true,
		}},
		"not observed":     {true, "provisioning", nil, apigen.InstancePermissions{Update: true, Delete: true}},
		"missing":          {true, "missing", nil, apigen.InstancePermissions{Update: true, Delete: true}},
		"being deleted":    {true, "deleting", withPassword, apigen.InstancePermissions{}},
		"unmanaged":        {false, "ready", withPassword, apigen.InstancePermissions{Operate: true, RevealCredentials: true, AssignTeam: true}},
		"without password": {false, "failed", &agentpb.Instance{}, apigen.InstancePermissions{Operate: true, AssignTeam: true}},
		"deleted":          {false, "deleted", nil, apigen.InstancePermissions{}},
	} {
		view := instanceView{
			GetInstanceRow: dbgen.GetInstanceRow{Instance: dbgen.Instance{Managed: test.managed, Status: test.status}}, observed: test.observed,
		}
		assert.Equal(t, test.want, view.permissions(everything), name)
		assert.Equal(t, apigen.InstancePermissions{}, view.permissions(func(authz.Action) bool { return false }), name)
	}
}

func TestInstanceView_Links(t *testing.T) {
	gitOps := config.GitOpsConfig{
		Provider:  config.GitProviderBitbucketDataCenter,
		Bitbucket: config.BitbucketConfig{BaseURL: "https://git.example.com/", ProjectKey: "OPS", RepositorySlug: "fleet"},
	}
	view := instanceView{environment: &dbgen.Environment{}}
	view.environment.Settings.Dragonfly.GrafanaURLTemplate = "https://grafana/{{name}}"
	view.Instance = dbgen.Instance{
		Name: "a&b", Engine: instancespec.EngineDragonfly, Managed: true, GitPresent: true, GitPath: new("clusters/x y/a.yaml"),
	}
	assert.Equal(t, apigen.InstanceLinks{
		Grafana: new("https://grafana/a%26b"),
		GitFile: new("https://git.example.com/projects/OPS/repos/fleet/browse/clusters/x%20y/a.yaml"),
	}, view.links(gitOps))
	view.Instance.GitPresent = false
	assert.Nil(t, view.links(gitOps).GitFile)
	view.Instance.GitPresent, view.Instance.Managed = true, false
	assert.Nil(t, view.links(gitOps).GitFile)
	view.Instance.Managed = true
	assert.Nil(t, view.links(config.GitOpsConfig{Provider: "local"}).GitFile)
	view.Instance.Engine = instancespec.EngineRedis
	assert.Nil(t, view.links(gitOps).Grafana)
}
