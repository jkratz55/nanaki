package httpapi

import (
	"context"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

// costCentersHandler manages the cost centers (SPEC §14.9).
type costCentersHandler struct {
	store  *db.Store
	access *access
}

// ListCostCenters returns one page of the cost centers.
func (h *costCentersHandler) ListCostCenters(
	ctx context.Context, request apigen.ListCostCentersRequestObject,
) (apigen.ListCostCentersResponseObject, error) {
	if err := h.access.toRead(ctx, authz.CatalogManage, authz.Resource{}); err != nil {
		return nil, err
	}
	rows, err := h.store.ListCostCenters(ctx)
	if err != nil {
		return nil, err
	}
	page := newPaging(request.Params.Page, request.Params.PageSize)
	return apigen.ListCostCenters200JSONResponse{
		Items: convert(pageOf(page, rows), newCostCenter), Page: page.number, PageSize: page.size, Total: len(rows),
	}, nil
}

func newCostCenter(row dbgen.CostCenter) apigen.CostCenter {
	return apigen.CostCenter{
		ID: parseID(row.ID), Code: row.Code, Name: row.Name, Active: row.Active, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// CreateCostCenter adds a cost center.
func (h *costCentersHandler) CreateCostCenter(
	ctx context.Context, request apigen.CreateCostCenterRequestObject,
) (apigen.CreateCostCenterResponseObject, error) {
	by, err := h.access.toChange(ctx, intent{
		permission: authz.CatalogManage, action: "cost_center.create",
		target: audit.Target{Type: "cost_center", Name: request.Body.Code},
	})
	if err != nil {
		return nil, err
	}
	row, err := db.InTx(ctx, h.store, func(tx *db.Tx) (dbgen.CostCenter, error) {
		return catalog.CreateCostCenter(ctx, tx, by, catalog.CostCenterInput{
			Code: &request.Body.Code, Name: &request.Body.Name, Active: request.Body.Active,
		})
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateCostCenter201JSONResponse{
		CostCenterResponseJSONResponse: apigen.CostCenterResponseJSONResponse(newCostCenter(row)),
	}, nil
}

// UpdateCostCenter changes a cost center.
func (h *costCentersHandler) UpdateCostCenter(
	ctx context.Context, request apigen.UpdateCostCenterRequestObject,
) (apigen.UpdateCostCenterResponseObject, error) {
	by, err := h.access.toChange(ctx, intent{
		permission: authz.CatalogManage, action: "cost_center.update",
		target: audit.Target{Type: "cost_center", ID: request.ID.String()},
	})
	if err != nil {
		return nil, err
	}
	row, err := db.InTx(ctx, h.store, func(tx *db.Tx) (dbgen.CostCenter, error) {
		return catalog.UpdateCostCenter(ctx, tx, by, request.ID.String(), catalog.CostCenterInput{
			Code: request.Body.Code, Name: request.Body.Name, Active: request.Body.Active,
		})
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateCostCenter200JSONResponse{
		CostCenterResponseJSONResponse: apigen.CostCenterResponseJSONResponse(newCostCenter(row)),
	}, nil
}
