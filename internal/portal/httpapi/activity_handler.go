package httpapi

import (
	"context"

	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

// activityHandler shows what happened to an instance (SPEC §14.4).
type activityHandler struct {
	store  *db.Store
	access *access
}

// ListInstanceActivity returns one page of the timeline of an instance.
func (h *activityHandler) ListInstanceActivity(
	ctx context.Context, request apigen.ListInstanceActivityRequestObject,
) (apigen.ListInstanceActivityResponseObject, error) {
	id, page := request.ID.String(), newPaging(request.Params.Page, request.Params.PageSize)
	list := apigen.ListInstanceActivity200JSONResponse{Page: page.number, PageSize: page.size, Items: []apigen.Activity{}}
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) error {
		if _, _, err := h.access.findInstance(ctx, queries, id); err != nil {
			return err
		}
		total, err := queries.CountInstanceActivity(ctx, id)
		if err != nil {
			return err
		}
		list.Total = int(total)
		rows, err := queries.ListInstanceActivity(ctx, dbgen.ListInstanceActivityParams{
			InstanceID: id, Skip: int32(page.skip()), MaxRows: int32(page.size), //nolint:gosec // The contract limits both.
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			view, err := activityView{row}.render()
			if err != nil {
				return err
			}
			list.Items = append(list.Items, view)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}
