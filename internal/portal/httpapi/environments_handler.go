package httpapi

import (
	"context"
	"encoding/json"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// environmentsHandler manages the environments (SPEC §14.9).
type environmentsHandler struct {
	store  *db.Store
	access *access
}

// ListEnvironments returns one page of the environments, in display order.
func (h *environmentsHandler) ListEnvironments(
	ctx context.Context, request apigen.ListEnvironmentsRequestObject,
) (apigen.ListEnvironmentsResponseObject, error) {
	if err := h.access.toRead(ctx, authz.CatalogManage, authz.Resource{}); err != nil {
		return nil, err
	}
	rows, err := h.store.ListEnvironments(ctx, nil)
	if err != nil {
		return nil, err
	}
	page := newPaging(request.Params.Page, request.Params.PageSize)
	items := []apigen.Environment{}
	for _, row := range pageOf(page, rows) {
		item, err := newEnvironment(row)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return apigen.ListEnvironments200JSONResponse{Items: items, Page: page.number, PageSize: page.size, Total: len(rows)}, nil
}

func newEnvironment(row dbgen.ListEnvironmentsRow) (apigen.Environment, error) {
	environment := row.Environment
	item := apigen.Environment{
		ID: parseID(environment.ID), Name: environment.Name, DisplayName: environment.DisplayName, Active: environment.Active,
		SortOrder: int(environment.SortOrder), CreatedAt: environment.CreatedAt, UpdatedAt: environment.UpdatedAt,
		Etag: catalog.EnvironmentETag(environment),
	}
	item.Cluster.ID, item.Cluster.Name = parseID(environment.ClusterID), row.ClusterName
	// The generated type describes the same document.
	document, err := json.Marshal(environment.Settings)
	if err != nil {
		return item, err
	}
	return item, json.Unmarshal(document, &item.Settings)
}

// GetEnvironment returns an environment.
func (h *environmentsHandler) GetEnvironment(
	ctx context.Context, request apigen.GetEnvironmentRequestObject,
) (apigen.GetEnvironmentResponseObject, error) {
	if err := h.access.toRead(ctx, authz.CatalogManage, authz.Resource{}); err != nil {
		return nil, err
	}
	environment, err := readEnvironment(ctx, h.store.Queries, request.ID.String())
	if err != nil {
		return nil, err
	}
	return apigen.GetEnvironment200JSONResponse{EnvironmentResponseJSONResponse: environment}, nil
}

func readEnvironment(ctx context.Context, queries *dbgen.Queries, id string) (apigen.EnvironmentResponseJSONResponse, error) {
	rows, err := queries.ListEnvironments(ctx, &id)
	if err != nil {
		return apigen.EnvironmentResponseJSONResponse{}, err
	}
	if len(rows) == 0 {
		return apigen.EnvironmentResponseJSONResponse{}, problem.NotFound("environment")
	}
	environment, err := newEnvironment(rows[0])
	return apigen.EnvironmentResponseJSONResponse(environment), err
}

// CreateEnvironment adds an environment.
func (h *environmentsHandler) CreateEnvironment(
	ctx context.Context, request apigen.CreateEnvironmentRequestObject,
) (apigen.CreateEnvironmentResponseObject, error) {
	body := request.Body
	by, err := h.access.toChange(ctx, intent{
		permission: authz.CatalogManage, action: "environment.create", target: audit.Target{Type: "environment", Name: body.Name},
	})
	if err != nil {
		return nil, err
	}
	environment, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.EnvironmentResponseJSONResponse, error) {
		row, err := catalog.CreateEnvironment(ctx, tx, by, catalog.EnvironmentInput{
			Name: &body.Name, ClusterID: optionalID(&body.ClusterID), DisplayName: &body.DisplayName, Active: body.Active,
			SortOrder: body.SortOrder, Settings: body.Settings,
		})
		if err != nil {
			return apigen.EnvironmentResponseJSONResponse{}, err
		}
		return readEnvironment(ctx, tx.Queries, row.ID)
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateEnvironment201JSONResponse{EnvironmentResponseJSONResponse: environment}, nil
}

// UpdateEnvironment changes an environment.
func (h *environmentsHandler) UpdateEnvironment(
	ctx context.Context, request apigen.UpdateEnvironmentRequestObject,
) (apigen.UpdateEnvironmentResponseObject, error) {
	body := request.Body
	by, err := h.access.toChange(ctx, intent{
		permission: authz.CatalogManage, action: "environment.update",
		target: audit.Target{Type: "environment", ID: request.ID.String()},
	})
	if err != nil {
		return nil, err
	}
	input := catalog.EnvironmentInput{
		ETag: new(orZero(request.Params.IfMatch)),
		Name: body.Name, ClusterID: optionalID(body.ClusterID), DisplayName: body.DisplayName, Active: body.Active,
		SortOrder: body.SortOrder,
	}
	if body.Settings != nil {
		input.Settings = *body.Settings
	}
	environment, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.EnvironmentResponseJSONResponse, error) {
		if _, err := catalog.UpdateEnvironment(ctx, tx, by, request.ID.String(), input); err != nil {
			return apigen.EnvironmentResponseJSONResponse{}, err
		}
		return readEnvironment(ctx, tx.Queries, request.ID.String())
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateEnvironment200JSONResponse{EnvironmentResponseJSONResponse: environment}, nil
}
