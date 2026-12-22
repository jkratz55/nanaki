package httpapi

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// instancesHandler shows the instances (SPEC §14.4).
type instancesHandler struct {
	store  *db.Store
	access *access
	gitOps config.GitOpsConfig
}

// ListInstances returns one page of the instances that the caller may see. Those without
// a team are for administrators.
func (h *instancesHandler) ListInstances(
	ctx context.Context, request apigen.ListInstancesRequestObject,
) (apigen.ListInstancesResponseObject, error) {
	caller, ok := auth.CallerFrom(ctx)
	if !ok {
		return nil, auth.ErrUnauthenticated
	}
	page := newPaging(request.Params.Page, request.Params.PageSize)
	filter := newInstanceFilter(caller, request.Params)
	filter.Skip, filter.MaxRows = int32(page.skip()), int32(page.size) //nolint:gosec // The contract limits both.
	list := apigen.ListInstances200JSONResponse{Page: page.number, PageSize: page.size, Items: []apigen.InstanceSummary{}}
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) error {
		total, err := queries.CountInstances(ctx, newInstanceCount(filter))
		if err != nil {
			return err
		}
		list.Total = int(total)
		rows, err := queries.ListInstances(ctx, filter)
		if err != nil {
			return err
		}
		around, err := readSurroundings(ctx, queries, convert(rows, func(row dbgen.ListInstancesRow) dbgen.Instance { return row.Instance }))
		if err != nil {
			return err
		}
		for _, row := range rows {
			view, err := newInstanceView(dbgen.GetInstanceRow(row), around)
			if err != nil {
				return err
			}
			list.Items = append(list.Items, view.summary())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

func newInstanceFilter(caller auth.Caller, params apigen.ListInstancesParams) dbgen.ListInstancesParams {
	filter := dbgen.ListInstancesParams{
		Everything: caller.IsAdmin, ViewerTeams: slices.Collect(maps.Keys(caller.Teams)),
		EnvironmentID: optionalID(params.EnvironmentID), Environment: params.Environment, ClusterID: optionalID(params.ClusterID),
		TeamID: optionalID(params.TeamID), Managed: params.Managed, Name: params.Name,
	}
	if params.IncludeDeleted != nil {
		filter.IncludeDeleted = *params.IncludeDeleted
	}
	if params.Engine != nil {
		filter.Engine = new(string(*params.Engine))
	}
	if params.Status != nil {
		filter.Statuses = convert(*params.Status, func(status apigen.InstanceStatus) string { return string(status) })
	}
	if params.Q != nil {
		filter.Text = *params.Q
	}
	if params.Sort != nil {
		filter.Sort = string(*params.Sort)
	}
	return filter
}

// newInstanceCount returns the same filter for counting.
func newInstanceCount(filter dbgen.ListInstancesParams) dbgen.CountInstancesParams {
	return dbgen.CountInstancesParams{
		Everything: filter.Everything, ViewerTeams: filter.ViewerTeams, IncludeDeleted: filter.IncludeDeleted,
		Statuses: filter.Statuses, Engine: filter.Engine, EnvironmentID: filter.EnvironmentID, Environment: filter.Environment,
		ClusterID: filter.ClusterID, TeamID: filter.TeamID, Managed: filter.Managed, Name: filter.Name, Text: filter.Text,
	}
}

// GetInstance returns everything about an instance.
func (h *instancesHandler) GetInstance(
	ctx context.Context, request apigen.GetInstanceRequestObject,
) (apigen.GetInstanceResponseObject, error) {
	var detail apigen.InstanceDetail
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) (err error) {
		detail, err = h.readInstance(ctx, queries, request.ID.String())
		return err
	})
	if err != nil {
		return nil, err
	}
	return apigen.GetInstance200JSONResponse(detail), nil
}

func (h *instancesHandler) readInstance(ctx context.Context, queries *dbgen.Queries, id string) (apigen.InstanceDetail, error) {
	row, err := queries.GetInstance(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return apigen.InstanceDetail{}, problem.NotFound("instance")
	}
	if err != nil {
		return apigen.InstanceDetail{}, err
	}
	resource := authz.Resource{}
	if row.Instance.TeamID != nil {
		resource.TeamID = *row.Instance.TeamID
	}
	caller, err := h.access.toReadInstance(ctx, resource)
	if err != nil {
		return apigen.InstanceDetail{}, err
	}
	around, err := readSurroundings(ctx, queries, []dbgen.Instance{row.Instance})
	if err != nil {
		return apigen.InstanceDetail{}, err
	}
	view, err := newInstanceView(row, around)
	if err != nil {
		return apigen.InstanceDetail{}, err
	}
	detail, err := view.detail()
	if err != nil {
		return apigen.InstanceDetail{}, err
	}
	detail.Permissions = view.permissions(func(action authz.Action) bool {
		return h.access.policy.Authorize(caller.Identity, action, resource) == nil
	})
	detail.Links = view.links(h.gitOps)
	operation, err := queries.FindActiveOperation(ctx, id)
	if err == nil {
		detail.ActiveOperation = &apigen.ActiveOperation{
			ID: parseID(operation.ID), Kind: apigen.OperationKind(operation.Kind), Status: apigen.OperationStatus(operation.Status),
			CreatedAt: operation.CreatedAt,
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return apigen.InstanceDetail{}, err
	}
	return detail, nil
}
