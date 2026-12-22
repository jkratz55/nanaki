package httpapi

import (
	"context"
	"slices"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

// versionsHandler manages the versions of the engines (SPEC §14.9).
type versionsHandler struct {
	store  *db.Store
	access *access
}

// ListVersions returns one page of the versions.
func (h *versionsHandler) ListVersions(
	ctx context.Context, request apigen.ListVersionsRequestObject,
) (apigen.ListVersionsResponseObject, error) {
	if err := h.access.toRead(ctx, authz.CatalogManage, authz.Resource{}); err != nil {
		return nil, err
	}
	rows, err := h.store.ListVersions(ctx)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row dbgen.Version) bool { return !isOfEngine(row.Engine, request.Params.Engine) })
	catalog.SortVersions(rows)
	page := newPaging(request.Params.Page, request.Params.PageSize)
	return apigen.ListVersions200JSONResponse{
		Items: convert(pageOf(page, rows), newVersion), Page: page.number, PageSize: page.size, Total: len(rows),
	}, nil
}

func newVersion(row dbgen.Version) apigen.Version {
	return apigen.Version{
		ID: parseID(row.ID), Engine: apigen.Engine(row.Engine), Version: row.Version, Image: row.Image,
		Status: apigen.VersionStatus(row.Status), IsDefault: row.IsDefault, Notes: row.Notes, LicenseNote: row.LicenseNote,
		CountsTowardVcpuLimit: row.CountsTowardVCPULimit, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// CreateVersion adds a version.
func (h *versionsHandler) CreateVersion(
	ctx context.Context, request apigen.CreateVersionRequestObject,
) (apigen.CreateVersionResponseObject, error) {
	body := request.Body
	by, err := h.access.toChange(ctx, intent{
		permission: authz.CatalogManage, action: "version.create",
		target: audit.Target{Type: "version", Name: string(body.Engine) + " " + body.Version},
	})
	if err != nil {
		return nil, err
	}
	row, err := db.InTx(ctx, h.store, func(tx *db.Tx) (dbgen.Version, error) {
		return catalog.CreateVersion(ctx, tx, by, catalog.VersionInput{
			Engine: (*instancespec.Engine)(&body.Engine), Version: &body.Version, Image: &body.Image,
			Status: (*instancespec.Status)(body.Status), IsDefault: body.IsDefault, Notes: body.Notes, LicenseNote: body.LicenseNote,
			CountsTowardVCPULimit: body.CountsTowardVcpuLimit,
		})
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateVersion201JSONResponse{VersionResponseJSONResponse: apigen.VersionResponseJSONResponse(newVersion(row))}, nil
}

// UpdateVersion changes a version.
func (h *versionsHandler) UpdateVersion(
	ctx context.Context, request apigen.UpdateVersionRequestObject,
) (apigen.UpdateVersionResponseObject, error) {
	body := request.Body
	by, err := h.access.toChange(ctx, intent{
		permission: authz.CatalogManage, action: "version.update", target: audit.Target{Type: "version", ID: request.ID.String()},
	})
	if err != nil {
		return nil, err
	}
	row, err := db.InTx(ctx, h.store, func(tx *db.Tx) (dbgen.Version, error) {
		return catalog.UpdateVersion(ctx, tx, by, request.ID.String(), catalog.VersionInput{
			Engine: (*instancespec.Engine)(body.Engine), Version: body.Version, Image: body.Image,
			Status: (*instancespec.Status)(body.Status), IsDefault: body.IsDefault, Notes: body.Notes, LicenseNote: body.LicenseNote,
			CountsTowardVCPULimit: body.CountsTowardVcpuLimit,
		})
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateVersion200JSONResponse{VersionResponseJSONResponse: apigen.VersionResponseJSONResponse(newVersion(row))}, nil
}
