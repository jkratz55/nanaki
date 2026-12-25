package clitest

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
)

// The IDs of what the functions below return.
var (
	InstanceID    = uuid.MustParse("01a2a330-0000-7000-8000-000000000101")
	ChangeID      = uuid.MustParse("01a2a330-0000-7000-8000-000000000201")
	OperationID   = uuid.MustParse("01a2a330-0000-7000-8000-000000000301")
	EnvironmentID = uuid.MustParse("01a2a330-0000-7000-8000-0000000000e1")
	TeamID        = uuid.MustParse("01a2a330-0000-7000-8000-0000000000aa")
	OtherTeamID   = uuid.MustParse("01a2a330-0000-7000-8000-0000000000ab")
	CostCenterID  = uuid.MustParse("01a2a330-0000-7000-8000-0000000000cc")
	clusterID     = uuid.MustParse("01a2a330-0000-7000-8000-0000000000c1")
	userID        = uuid.MustParse("01a2a330-0000-7000-8000-000000000001")
)

var noon = time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)

// Page is a page with everything there is.
func Page[T any](items ...T) map[string]any {
	if items == nil {
		items = []T{}
	}
	return map[string]any{"items": items, "page": 1, "pageSize": 25, "total": len(items)}
}

// Me is a developer in the team payments.
func Me() apiclient.Me {
	var me apiclient.Me
	encode(map[string]any{
		"user":  map[string]any{"id": userID, "email": "dev@example.com", "name": "Devin Developer", "isAdmin": false},
		"teams": []any{map[string]any{"id": TeamID, "slug": "payments", "name": "Payments", "role": "owner"}},
	}, &me)
	return me
}

// Environment is called prod, where changes need an approval.
func Environment() apiclient.CatalogEnvironment {
	limits := map[string]any{
		"enabled": true, "namespace": "redis", "minMemoryMb": 256, "maxMemoryMb": 65536, "memoryStepMb": 256,
		"allowedReplicas": []int{3, 5}, "defaultReplicas": 3, "maxShards": 16, "minMemoryPerShardMb": 512,
		"tieringEnabled": true, "maxTieringStorageGb": 1024,
	}
	var environment apiclient.CatalogEnvironment
	encode(map[string]any{
		"id": EnvironmentID, "name": "prod", "displayName": "Production", "production": true, "mergePolicy": "approval",
		"cluster":      map[string]any{"id": clusterID, "name": "aks-prod", "connected": true},
		"tlsAvailable": true, "keyVaultEnabled": true, "redis": limits, "dragonfly": limits,
	}, &environment)
	return environment
}

// Team is a team with a slug.
func Team(id apiclient.ID, slug string) apiclient.Team {
	role := apiclient.TeamRoleOwner
	return apiclient.Team{ID: id, Slug: slug, Name: slug, Active: true, MemberCount: 1, InstanceCount: 1, MyRole: &role}
}

// CostCenter is CC-4411.
func CostCenter() apiclient.CostCenterRef {
	return apiclient.CostCenterRef{ID: CostCenterID, Code: "CC-4411", Name: "Payments Platform"}
}

// Redis is a managed instance called orders in prod, which is ready.
func Redis() apiclient.InstanceDetail {
	etag := `"9f2c"`
	config := map[string]string{"maxmemory-policy": "noeviction", "timeout": "60"}
	storage := 8
	master, replica := apiclient.InstancePodRoleMaster, apiclient.InstancePodRoleReplica
	instance := apiclient.InstanceDetail{
		ID: InstanceID, Name: "orders", Engine: apiclient.EngineRedis, ResourceKind: apiclient.ResourceKindRedisInstance, Managed: true,
		Status:      apiclient.InstanceStatusReady,
		Environment: &apiclient.InstanceEnvironment{ID: EnvironmentID, Name: "prod", DisplayName: "Production", Production: true},
		Cluster:     apiclient.InstanceCluster{ID: clusterID, Name: "aks-prod", Connected: true, LastHeartbeatAt: &noon},
		Namespace:   "redis", Team: &apiclient.TeamRef{ID: TeamID, Slug: "payments", Name: "Payments"},
		Version: "8.12.2", MemoryMb: 4096, Replicas: 3, ReadyReplicas: 3, TLS: true, CreatedAt: noon, ObservedAt: &noon, StorageGb: &storage,
		DesiredSpec: &apiclient.InstanceSpec{
			SpecVersion: 1, Engine: apiclient.EngineRedis, Name: "orders", Environment: "prod", Team: "payments", CostCenter: "CC-4411",
			Version: "8.12.2", MemoryMb: 4096, Replicas: 3, TLS: true, Config: &config,
		},
		DesiredSpecEtag: &etag, FirstReadyAt: &noon,
		Pods: []apiclient.InstancePod{
			{Name: "orders-server-0", Component: apiclient.InstancePodComponentEngine, Role: &master, Ready: true, Node: "node-1", StartedAt: &noon, UpToDate: true},
			{Name: "orders-server-1", Component: apiclient.InstancePodComponentEngine, Role: &replica, WaitingReason: "ImagePullBackOff", UpToDate: true},
		},
		Conditions: []apiclient.InstanceCondition{{Type: "Ready", Status: apiclient.InstanceConditionStatusTrue, Reason: "AllReady"}},
	}
	costCenter := CostCenter()
	instance.CostCenter = &costCenter
	instance.Connection.Primary = &apiclient.Endpoint{Host: "orders-haproxy.redis.svc.cluster.local", Port: 6379}
	instance.Connection.ReadOnly = &apiclient.Endpoint{Host: "orders-haproxy.redis.svc.cluster.local", Port: 6380}
	instance.Connection.TLS, instance.Connection.AuthEnabled = true, true
	return instance
}

// Dragonfly is a managed instance called sessions in prod with a snapshot every night.
func Dragonfly() apiclient.InstanceDetail {
	instance := Redis()
	instance.Name, instance.Engine, instance.ResourceKind = "sessions", apiclient.EngineDragonfly, apiclient.ResourceKindDragonfly
	cron, storage := "0 3 * * *", 16
	instance.Dragonfly = &apiclient.InstanceDragonfly{Shards: 4, SnapshotCron: &cron, SnapshotStorageGb: &storage}
	instance.StorageGb = nil
	encode(map[string]any{
		"specVersion": 1, "engine": "dragonfly", "name": "sessions", "environment": "prod", "team": "payments", "costCenter": "CC-4411",
		"version": "2.2.1", "memoryMb": 8192, "replicas": 2, "tls": true,
		"dragonfly": map[string]any{"shards": 4, "snapshot": map[string]any{"cron": cron, "storageGb": storage, "storageClassName": "standard"}},
	}, instance.DesiredSpec)
	instance.DesiredSpec.Config = nil
	return instance
}

// Summary is what a list says about an instance.
func Summary(instance apiclient.InstanceDetail) apiclient.InstanceSummary {
	var summary apiclient.InstanceSummary
	encode(instance, &summary)
	return summary
}

// Change is a change request for an instance.
func Change(instance apiclient.InstanceDetail, kind apiclient.ChangeRequestType, status apiclient.ChangeRequestStatus) apiclient.ChangeRequest {
	change := apiclient.ChangeRequest{
		ID: ChangeID, Type: kind, Status: status, Source: apiclient.ChangeRequestSourcePortal, MergePolicy: apiclient.MergePolicyApproval,
		RequestedBy:  &apiclient.UserRef{ID: userID, Email: "dev@example.com", Name: "Devin Developer"},
		Diff:         []apiclient.ChangedField{{Field: "memoryMb", From: 4096, To: 8192}},
		Consequences: []apiclient.Consequence{{Code: apiclient.ConsequenceCodeRollingRestart, Message: "Pods will be replaced one at a time."}},
		PullRequest:  &apiclient.PullRequestRef{ID: 412, URL: "https://git.example.com/pull-requests/412"},
		CreatedAt:    noon, UpdatedAt: noon,
	}
	change.Instance.ID, change.Instance.Name, change.Instance.Engine = instance.ID, instance.Name, instance.Engine
	return change
}

// Operation is an operation on an instance. The result may be nil.
func Operation(kind apiclient.OperationKind, status apiclient.OperationStatus, result any) apiclient.Operation {
	operation := apiclient.Operation{
		ID: OperationID, InstanceID: InstanceID, Kind: kind, Status: status, Progress: []apiclient.OperationProgress{},
		RequestedBy: &apiclient.UserRef{ID: userID, Email: "dev@example.com", Name: "Devin Developer"}, CreatedAt: noon, Deadline: noon,
	}
	if result != nil {
		operation.Result = &apiclient.OperationResult{}
		encode(result, operation.Result)
	}
	return operation
}

// Diagnostic is a diagnostic that has found something.
func Diagnostic(kind apiclient.DiagnosticKind, data any) apiclient.Operation {
	operation := Operation(apiclient.OperationKindDiagnostic, apiclient.OperationStatusSucceeded, map[string]any{
		"kind": kind, "collectedAt": noon, "pod": "orders-server-0", "data": data,
	})
	operation.Params.Diagnostic = &kind
	return operation
}

// encode copies one value to another with the same properties in JSON. The fixtures are
// constants, so it cannot fail once it has worked.
func encode(from, to any) {
	encoded, err := json.Marshal(from)
	if err == nil {
		err = json.Unmarshal(encoded, to)
	}
	if err != nil {
		panic(err)
	}
}
