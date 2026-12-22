package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

const bytesPerGiB = 1 << 30

// surroundings is what instances refer to.
type surroundings struct {
	environments map[string]dbgen.Environment
	openChanges  map[string]dbgen.ListOpenChangesRow // by instance
}

func readSurroundings(ctx context.Context, queries *dbgen.Queries, rows []dbgen.Instance) (surroundings, error) {
	around := surroundings{environments: map[string]dbgen.Environment{}, openChanges: map[string]dbgen.ListOpenChangesRow{}}
	environments, err := queries.ListEnvironments(ctx, nil)
	if err != nil {
		return around, err
	}
	for _, row := range environments {
		around.environments[row.Environment.ID] = row.Environment
	}
	changes, err := queries.ListOpenChanges(ctx, convert(rows, func(row dbgen.Instance) string { return row.ID }))
	if err != nil {
		return around, err
	}
	for _, change := range changes {
		around.openChanges[change.InstanceID] = change
	}
	return around, nil
}

// instanceView is an instance as clients see it.
type instanceView struct {
	dbgen.GetInstanceRow
	observed    *agentpb.Instance  // nil if there is nothing in the cluster
	environment *dbgen.Environment // nil if the cluster has none
	openChange  *dbgen.ListOpenChangesRow
}

func newInstanceView(row dbgen.GetInstanceRow, around surroundings) (instanceView, error) {
	view := instanceView{GetInstanceRow: row}
	if id := row.Instance.EnvironmentID; id != nil {
		if environment, found := around.environments[*id]; found {
			view.environment = &environment
		}
	}
	if change, found := around.openChanges[row.Instance.ID]; found {
		view.openChange = &change
	}
	var err error
	view.observed, err = instances.DecodeObserved(row.Instance.Observed)
	return view, err
}

func (v instanceView) summary() apigen.InstanceSummary {
	row := v.Instance
	summary := apigen.InstanceSummary{
		ID: parseID(row.ID), Name: row.Name, Namespace: row.Namespace, Engine: apigen.Engine(row.Engine),
		ResourceKind: apigen.ResourceKind(row.ResourceKind), Managed: row.Managed, Status: apigen.InstanceStatus(row.Status),
		StatusMessage: v.observed.GetMessage(), Version: orZero(row.Version), MemoryMb: int(orZero(row.MemoryMb)),
		Replicas: int(orZero(row.Replicas)), ReadyReplicas: int(v.observed.GetReadyReplicas()), TLS: v.tls(),
		ObservedAt: row.ObservedAt, Stale: !v.ClusterConnected, ManifestDrift: row.ManifestDrift, CreatedAt: row.CreatedAt,
		Cluster: apigen.InstanceCluster{
			ID: parseID(row.ClusterID), Name: v.ClusterName, Connected: v.ClusterConnected,
			LastHeartbeatAt: v.ClusterLastHeartbeatAt, DisconnectedAt: v.ClusterDisconnectedAt,
		},
	}
	if v.ClusterConnected {
		summary.Cluster.DisconnectedAt = nil // That was before.
	}
	if v.environment != nil {
		summary.Environment = &apigen.InstanceEnvironment{
			ID: parseID(v.environment.ID), Name: v.environment.Name, DisplayName: v.environment.DisplayName,
			Production: v.environment.Settings.Production,
		}
	}
	if row.TeamID != nil {
		summary.Team = &apigen.TeamRef{ID: parseID(*row.TeamID), Slug: orZero(v.TeamSlug), Name: orZero(v.TeamName)}
	}
	if row.CostCenterID != nil {
		summary.CostCenter = &apigen.CostCenterRef{
			ID: parseID(*row.CostCenterID), Code: orZero(v.CostCenterCode), Name: orZero(v.CostCenterName),
		}
	}
	if v.openChange != nil {
		summary.OpenChangeRequest = &apigen.ChangeRequestRef{
			ID: parseID(v.openChange.ID), Type: apigen.ChangeRequestType(v.openChange.Type),
			Status: apigen.ChangeRequestStatus(v.openChange.Status),
		}
	}
	return summary
}

// tls says what was asked for or, if nobody has asked the Portal, how it is.
func (v instanceView) tls() bool {
	if v.Instance.DesiredSpec != nil {
		return v.Instance.DesiredSpec.TLS
	}
	return v.observed.GetEndpoints().GetTls()
}

// detail returns everything but the permissions, the links and the operation in progress.
func (v instanceView) detail() (apigen.InstanceDetail, error) {
	summary := v.summary()
	detail := apigen.InstanceDetail{
		ID: summary.ID, Name: summary.Name, Namespace: summary.Namespace, Engine: summary.Engine, ResourceKind: summary.ResourceKind,
		Managed: summary.Managed, Status: summary.Status, StatusMessage: summary.StatusMessage, Version: summary.Version,
		MemoryMb: summary.MemoryMb, Replicas: summary.Replicas, ReadyReplicas: summary.ReadyReplicas, TLS: summary.TLS,
		ObservedAt: summary.ObservedAt, Stale: summary.Stale, ManifestDrift: summary.ManifestDrift, CreatedAt: summary.CreatedAt,
		Cluster: summary.Cluster, Environment: summary.Environment, Team: summary.Team, CostCenter: summary.CostCenter,
		OpenChangeRequest: summary.OpenChangeRequest,

		FirstReadyAt: v.Instance.FirstReadyAt, GitPath: v.Instance.GitPath,
		Connection: v.connection(), Credentials: newInstanceCredentials(v.observed.GetCredentials()),
		Pods: convert(v.observed.GetPods(), newInstancePod), Conditions: convert(v.observed.GetConditions(), newInstanceCondition),
		Rollout: newInstanceRollout(v.observed.GetRollout()), Dragonfly: v.dragonfly(), StorageGb: v.storageGb(),
	}
	if v.Instance.DesiredSpec == nil {
		return detail, nil
	}
	document, err := instancespec.CanonicalJSON(*v.Instance.DesiredSpec)
	if err != nil {
		return detail, err
	}
	sum := sha256.Sum256(document)
	detail.DesiredSpecEtag = new(`"` + hex.EncodeToString(sum[:]) + `"`)
	// The generated type describes the same document.
	return detail, json.Unmarshal(document, &detail.DesiredSpec)
}

func (v instanceView) connection() apigen.InstanceConnection {
	endpoints, credentials := v.observed.GetEndpoints(), v.observed.GetCredentials()
	connection := apigen.InstanceConnection{
		Primary:  newEndpoint(endpoints.GetPrimaryHost(), endpoints.GetPrimaryPort()),
		ReadOnly: newEndpoint(endpoints.GetReadOnlyHost(), endpoints.GetReadOnlyPort()),
		TLS:      endpoints.GetTls(), CertificateNotAfter: optionalTime(endpoints.GetCertificateNotAfter()),
		AuthEnabled: credentials.GetAuthEnabled(),
	}
	if ca := endpoints.GetCaPem(); ca != "" {
		connection.CaPem = &ca
	}
	if host := endpoints.GetSentinelHost(); host != "" {
		connection.Sentinel = &apigen.SentinelEndpoint{
			Host: host, Port: int(endpoints.GetSentinelPort()), MasterGroup: endpoints.GetSentinelMasterGroup(),
		}
	}
	connection.KeyVault.Configured, connection.KeyVault.Synced = credentials.GetKeyVaultConfigured(), credentials.GetKeyVaultSynced()
	connection.KeyVault.SecretName, connection.KeyVault.Message = credentials.GetKeyVaultSecretName(), credentials.GetKeyVaultMessage()
	return connection
}

func newEndpoint(host string, port int32) *apigen.Endpoint {
	if host == "" {
		return nil
	}
	return &apigen.Endpoint{Host: host, Port: int(port)}
}

func newInstanceCredentials(info *agentpb.CredentialsInfo) apigen.InstanceCredentials {
	return apigen.InstanceCredentials{
		PasswordVersion: info.GetPasswordVersion(), LastRotatedAt: optionalTime(info.GetLastRotatedAt()),
		RotationPhase: info.GetRotationPhase(), RotationFinalizeAfter: optionalTime(info.GetRotationFinalizeAfter()),
	}
}

func newInstancePod(pod *agentpb.PodInfo) apigen.InstancePod {
	view := apigen.InstancePod{
		Name: pod.GetName(), Component: apigen.InstancePodComponentEngine, Image: pod.GetImage(), Node: pod.GetNode(),
		Ready: pod.GetReady(), Restarts: int(pod.GetRestarts()), StartedAt: optionalTime(pod.GetStartedAt()),
		UpToDate: pod.GetUpToDate(), WaitingReason: pod.GetWaitingReason(),
	}
	if pod.GetComponent() == agentpb.Component_COMPONENT_PROXY {
		view.Component = apigen.InstancePodComponentProxy
	}
	switch pod.GetRole() {
	case agentpb.Role_ROLE_MASTER:
		view.Role = new(apigen.InstancePodRoleMaster)
	case agentpb.Role_ROLE_REPLICA:
		view.Role = new(apigen.InstancePodRoleReplica)
	}
	return view
}

func newInstanceCondition(condition *agentpb.Condition) apigen.InstanceCondition {
	view := apigen.InstanceCondition{
		Type: condition.GetType(), Status: apigen.InstanceConditionStatus(condition.GetStatus()), Reason: condition.GetReason(),
		Message: condition.GetMessage(), LastTransitionTime: optionalTime(condition.GetLastTransitionTime()),
	}
	if !view.Status.Valid() {
		view.Status = apigen.InstanceConditionStatusUnknown
	}
	return view
}

func newInstanceRollout(rollout *agentpb.RolloutInfo) apigen.InstanceRollout {
	return apigen.InstanceRollout{
		InProgress: rollout.GetInProgress(), Stalled: rollout.GetStalled(), Step: rollout.GetStep(), Message: rollout.GetMessage(),
		StartedAt: optionalTime(rollout.GetStartedAt()),
	}
}

func (v instanceView) dragonfly() *apigen.InstanceDragonfly {
	if v.Instance.Engine != instancespec.EngineDragonfly {
		return nil
	}
	if spec := v.Instance.DesiredSpec; spec != nil && spec.Dragonfly != nil {
		view := &apigen.InstanceDragonfly{Shards: spec.Dragonfly.Shards}
		if snapshot := spec.Dragonfly.Snapshot; snapshot != nil {
			view.SnapshotCron, view.SnapshotStorageGb = &snapshot.Cron, &snapshot.StorageGb
		}
		if tiering := spec.Dragonfly.Tiering; tiering != nil {
			view.TieringStorageGb = &tiering.StorageGb
		}
		return view
	}
	view := &apigen.InstanceDragonfly{
		Shards: int(v.observed.GetShards()), SnapshotStorageGb: toGiB(v.observed.GetStorageBytes()),
		TieringStorageGb: toGiB(v.observed.GetTieringStorageBytes()),
	}
	if cron := v.observed.GetSnapshotCron(); cron != "" || view.SnapshotStorageGb != nil {
		view.SnapshotCron = &cron
	}
	return view
}

// storageGb returns the size of the data volume, which only Redis has.
func (v instanceView) storageGb() *int {
	if v.Instance.Engine != instancespec.EngineRedis {
		return nil
	}
	if spec := v.Instance.DesiredSpec; spec != nil && spec.Redis != nil {
		return &spec.Redis.StorageGb
	}
	return toGiB(v.observed.GetStorageBytes())
}

// toGiB rounds up. It returns nil for nothing.
func toGiB(bytes int64) *int {
	if bytes <= 0 {
		return nil
	}
	return new(int((bytes + bytesPerGiB - 1) / bytesPerGiB))
}

// permissions says what the caller may do now. isAllowed knows about their role, the rest
// depends on the instance.
func (v instanceView) permissions(isAllowed func(authz.Action) bool) apigen.InstancePermissions {
	status, managed := instances.Status(v.Instance.Status), v.Instance.Managed
	change := managed && status.AllowsChanges()
	operate := status.AllowsOperations() && v.observed != nil
	hasPassword := v.observed.GetCredentials().GetAuthEnabled()
	return apigen.InstancePermissions{
		Update:            change && isAllowed(authz.InstanceUpdate),
		Delete:            change && isAllowed(authz.InstanceDelete),
		Operate:           operate && isAllowed(authz.InstanceOperate),
		RevealCredentials: operate && hasPassword && isAllowed(authz.InstanceRevealCredentials),
		RotateCredentials: operate && hasPassword && managed && isAllowed(authz.InstanceRotateCredentials),
		AssignTeam:        !managed && status.IsLive() && isAllowed(authz.InstanceAssignTeam),
	}
}

func (v instanceView) links(gitOps config.GitOpsConfig) apigen.InstanceLinks {
	links := apigen.InstanceLinks{}
	if v.openChange != nil {
		links.PullRequest = v.openChange.PRURL
	}
	if v.environment != nil {
		template := v.environment.Settings.Redis.GrafanaURLTemplate
		if v.Instance.Engine == instancespec.EngineDragonfly {
			template = v.environment.Settings.Dragonfly.GrafanaURLTemplate
		}
		if template != "" {
			links.Grafana = new(strings.NewReplacer(
				"{{namespace}}", url.QueryEscape(v.Instance.Namespace), "{{name}}", url.QueryEscape(v.Instance.Name),
			).Replace(template))
		}
	}
	isInGit := v.Instance.Managed && v.Instance.GitPresent && v.Instance.GitPath != nil
	if isInGit && gitOps.Provider == config.GitProviderBitbucketDataCenter {
		file := (&url.URL{Path: *v.Instance.GitPath}).EscapedPath()
		links.GitFile = new(strings.TrimSuffix(gitOps.Bitbucket.BaseURL, "/") + "/projects/" + url.PathEscape(gitOps.Bitbucket.ProjectKey) +
			"/repos/" + url.PathEscape(gitOps.Bitbucket.RepositorySlug) + "/browse/" + file)
	}
	return links
}

func optionalTime(at *timestamppb.Timestamp) *time.Time {
	if at == nil {
		return nil
	}
	return new(at.AsTime())
}

// orZero returns what the pointer points to, or the zero value.
func orZero[T any](pointer *T) T {
	if pointer == nil {
		var zero T
		return zero
	}
	return *pointer
}
