package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
	"github.com/jkratz55/nanaki/internal/secret"
)

// clustersHandler manages the clusters and the tokens of their Agents (SPEC §14.9).
type clustersHandler struct {
	store  *db.Store
	access *access
}

// ListClusters returns one page of the clusters.
func (h *clustersHandler) ListClusters(
	ctx context.Context, request apigen.ListClustersRequestObject,
) (apigen.ListClustersResponseObject, error) {
	if err := h.access.toRead(ctx, authz.ClusterManage, authz.Resource{}); err != nil {
		return nil, err
	}
	clusters, err := readClusters(ctx, h.store.Queries, nil)
	if err != nil {
		return nil, err
	}
	if wanted := request.Params.Connected; wanted != nil {
		clusters = slices.DeleteFunc(clusters, func(cluster apigen.Cluster) bool { return cluster.Connected != *wanted })
	}
	if sort := request.Params.Sort; sort != nil && *sort == apigen.ListClustersParamsSortMinusName {
		slices.Reverse(clusters)
	}
	page := newPaging(request.Params.Page, request.Params.PageSize)
	return apigen.ListClusters200JSONResponse{
		Items: pageOf(page, clusters), Page: page.number, PageSize: page.size, Total: len(clusters),
	}, nil
}

// readClusters returns all clusters by name, or only the one with the ID.
func readClusters(ctx context.Context, queries *dbgen.Queries, id *string) ([]apigen.Cluster, error) {
	rows, err := queries.ListClusters(ctx, id)
	if err != nil {
		return nil, err
	}
	environments, err := queries.ListEnvironments(ctx, nil)
	if err != nil {
		return nil, err
	}
	byCluster := make(map[string]*dbgen.Environment, len(environments))
	for _, row := range environments {
		byCluster[row.Environment.ClusterID] = &row.Environment
	}
	clusters := make([]apigen.Cluster, len(rows))
	for i, row := range rows {
		if clusters[i], err = newCluster(row, byCluster[row.Cluster.ID]); err != nil {
			return nil, err
		}
	}
	return clusters, nil
}

// newCluster converts a cluster and its environment, which may be nil.
func newCluster(row dbgen.ListClustersRow, environment *dbgen.Environment) (apigen.Cluster, error) {
	cluster := row.Cluster
	item := apigen.Cluster{
		ID: parseID(cluster.ID), Name: cluster.Name, DisplayName: cluster.DisplayName, Description: cluster.Description,
		Connected: cluster.Connected, ConnectedAt: cluster.ConnectedAt, DisconnectedAt: cluster.DisconnectedAt,
		LastHeartbeatAt: cluster.LastHeartbeatAt, AgentVersion: cluster.AgentVersion, KubernetesVersion: cluster.KubernetesVersion,
		Warnings: []apigen.Warning{}, CreatedAt: cluster.CreatedAt, UpdatedAt: cluster.UpdatedAt,
	}
	item.InstanceCounts.Managed, item.InstanceCounts.Unmanaged = int(row.ManagedInstances), int(row.UnmanagedInstances)
	if cluster.ConnectedAt != nil {
		var capabilities apigen.ClusterCapabilities
		if err := json.Unmarshal(cluster.Capabilities, &capabilities); err != nil {
			return item, fmt.Errorf("capabilities of cluster %s: %w", cluster.Name, err)
		}
		if capabilities.WatchNamespaces == nil { // written as null
			capabilities.WatchNamespaces = []string{}
		}
		item.Capabilities = &capabilities
	}
	if environment != nil {
		item.Environment = &apigen.InstanceEnvironment{
			ID: parseID(environment.ID), Name: environment.Name, DisplayName: environment.DisplayName,
			Production: environment.Settings.Production,
		}
		if item.Capabilities != nil {
			item.Warnings = namespaceWarnings(environment.Settings, item.Capabilities.WatchNamespaces)
		}
	}
	return item, nil
}

// namespaceWarnings returns a warning for every engine whose instances the Agent would
// never report, because it does not look at their namespace. No watched namespaces
// means all of them.
func namespaceWarnings(settings instancespec.EnvironmentSettings, watched []string) []apigen.Warning {
	warnings := []apigen.Warning{}
	for _, engine := range []instancespec.Engine{instancespec.EngineRedis, instancespec.EngineDragonfly} {
		limits := settings.ForEngine(engine)
		if limits.Enabled && len(watched) > 0 && !slices.Contains(watched, limits.Namespace) {
			warnings = append(warnings, apigen.Warning{Code: "namespace_not_watched", Message: fmt.Sprintf(
				"The Agent does not watch the namespace %q, so instances of %s there would never be reported.", limits.Namespace, engine)})
		}
	}
	return warnings
}

// GetCluster returns a cluster.
func (h *clustersHandler) GetCluster(
	ctx context.Context, request apigen.GetClusterRequestObject,
) (apigen.GetClusterResponseObject, error) {
	if err := h.access.toRead(ctx, authz.ClusterManage, authz.Resource{}); err != nil {
		return nil, err
	}
	cluster, err := readCluster(ctx, h.store.Queries, request.ID.String())
	if err != nil {
		return nil, err
	}
	return apigen.GetCluster200JSONResponse{ClusterResponseJSONResponse: cluster}, nil
}

func readCluster(ctx context.Context, queries *dbgen.Queries, id string) (apigen.ClusterResponseJSONResponse, error) {
	clusters, err := readClusters(ctx, queries, &id)
	if err != nil {
		return apigen.ClusterResponseJSONResponse{}, err
	}
	if len(clusters) == 0 {
		return apigen.ClusterResponseJSONResponse{}, problem.NotFound("cluster")
	}
	return apigen.ClusterResponseJSONResponse(clusters[0]), nil
}

// intent returns the wish to change a cluster.
func (h *clustersHandler) intent(action string, id uuid.UUID) intent {
	return intent{permission: authz.ClusterManage, action: action, target: audit.Target{Type: "cluster", ID: id.String()}}
}

// CreateCluster registers a cluster.
func (h *clustersHandler) CreateCluster(
	ctx context.Context, request apigen.CreateClusterRequestObject,
) (apigen.CreateClusterResponseObject, error) {
	body := request.Body
	by, err := h.access.toChange(ctx, intent{
		permission: authz.ClusterManage, action: "cluster.create", target: audit.Target{Type: "cluster", Name: body.Name},
	})
	if err != nil {
		return nil, err
	}
	cluster, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.ClusterResponseJSONResponse, error) {
		row, err := catalog.CreateCluster(ctx, tx, by, catalog.ClusterInput{
			Name: &body.Name, DisplayName: &body.DisplayName, Description: body.Description,
		})
		if err != nil {
			return apigen.ClusterResponseJSONResponse{}, err
		}
		return readCluster(ctx, tx.Queries, row.ID)
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateCluster201JSONResponse{ClusterResponseJSONResponse: cluster}, nil
}

// UpdateCluster changes how a cluster is described.
func (h *clustersHandler) UpdateCluster(
	ctx context.Context, request apigen.UpdateClusterRequestObject,
) (apigen.UpdateClusterResponseObject, error) {
	body := request.Body
	by, err := h.access.toChange(ctx, h.intent("cluster.update", request.ID))
	if err != nil {
		return nil, err
	}
	cluster, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.ClusterResponseJSONResponse, error) {
		_, err := catalog.UpdateCluster(ctx, tx, by, request.ID.String(), catalog.ClusterInput{
			Name: body.Name, DisplayName: body.DisplayName, Description: body.Description,
		})
		if err != nil {
			return apigen.ClusterResponseJSONResponse{}, err
		}
		return readCluster(ctx, tx.Queries, request.ID.String())
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateCluster200JSONResponse{ClusterResponseJSONResponse: cluster}, nil
}

// DeleteCluster forgets a cluster.
func (h *clustersHandler) DeleteCluster(
	ctx context.Context, request apigen.DeleteClusterRequestObject,
) (apigen.DeleteClusterResponseObject, error) {
	by, err := h.access.toChange(ctx, h.intent("cluster.delete", request.ID))
	if err != nil {
		return nil, err
	}
	err = h.store.WithTx(ctx, func(tx *db.Tx) error { return catalog.DeleteCluster(ctx, tx, by, request.ID.String()) })
	if err != nil {
		return nil, err
	}
	return apigen.DeleteCluster204Response{}, nil
}

// ListClusterTokens returns one page of a cluster's tokens, the newest first.
func (h *clustersHandler) ListClusterTokens(
	ctx context.Context, request apigen.ListClusterTokensRequestObject,
) (apigen.ListClusterTokensResponseObject, error) {
	if err := h.access.toRead(ctx, authz.ClusterManage, authz.Resource{}); err != nil {
		return nil, err
	}
	if _, err := readCluster(ctx, h.store.Queries, request.ID.String()); err != nil {
		return nil, err
	}
	rows, err := h.store.ListClusterTokens(ctx, request.ID.String())
	if err != nil {
		return nil, err
	}
	page := newPaging(request.Params.Page, request.Params.PageSize)
	return apigen.ListClusterTokens200JSONResponse{
		Items: convert(pageOf(page, rows), newClusterToken), Page: page.number, PageSize: page.size, Total: len(rows),
	}, nil
}

func newClusterToken(row dbgen.ListClusterTokensRow) apigen.ClusterToken {
	token := row.ClusterToken
	item := apigen.ClusterToken{
		ID: parseID(token.ID), Description: token.Description, CreatedAt: token.CreatedAt, LastUsedAt: token.LastUsedAt,
		RevokedAt: token.RevokedAt,
	}
	if token.CreatedBy != nil {
		item.CreatedBy = &apigen.UserRef{ID: parseID(*token.CreatedBy), Email: *row.CreatorEmail, Name: *row.CreatorName}
	}
	return item
}

// CreateClusterToken creates a token for the cluster's Agent. This is the only response
// that contains it.
func (h *clustersHandler) CreateClusterToken(
	ctx context.Context, request apigen.CreateClusterTokenRequestObject,
) (apigen.CreateClusterTokenResponseObject, error) {
	by, err := h.access.toChange(ctx, h.intent("cluster_token.create", request.ID))
	if err != nil {
		return nil, err
	}
	var token secret.Value
	row, err := db.InTx(ctx, h.store, func(tx *db.Tx) (row dbgen.ClusterToken, err error) {
		row, token, err = catalog.CreateClusterToken(ctx, tx, by, request.ID.String(), request.Body.Description)
		return row, err
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateClusterToken201JSONResponse{ID: parseID(row.ID), Token: token.Reveal(), CreatedAt: row.CreatedAt}, nil
}

// RevokeClusterToken makes a token useless.
func (h *clustersHandler) RevokeClusterToken(
	ctx context.Context, request apigen.RevokeClusterTokenRequestObject,
) (apigen.RevokeClusterTokenResponseObject, error) {
	by, err := h.access.toChange(ctx, h.intent("cluster_token.revoke", request.ID))
	if err != nil {
		return nil, err
	}
	err = h.store.WithTx(ctx, func(tx *db.Tx) error {
		return catalog.RevokeClusterToken(ctx, tx, by, request.ID.String(), request.TokenID.String())
	})
	if err != nil {
		return nil, err
	}
	return apigen.RevokeClusterToken204Response{}, nil
}
