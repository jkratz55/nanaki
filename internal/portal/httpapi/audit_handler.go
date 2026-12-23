package httpapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

// auditHandler shows the audit log to administrators (SPEC §14.9).
type auditHandler struct {
	store  *db.Store
	access *access
}

// ListAuditEntries returns one page of the entries that match all filters.
func (h *auditHandler) ListAuditEntries(
	ctx context.Context, request apigen.ListAuditEntriesRequestObject,
) (apigen.ListAuditEntriesResponseObject, error) {
	if err := h.access.toRead(ctx, authz.AuditRead, authz.Resource{}); err != nil {
		return nil, err
	}
	params := request.Params
	page := newPaging(params.Page, params.PageSize)
	list := apigen.ListAuditEntries200JSONResponse{Page: page.number, PageSize: page.size, Items: []apigen.AuditEntry{}}
	filter := dbgen.CountAuditEntriesParams{
		Actor: orZero(params.Actor), Action: params.Action, TargetType: params.TargetType, InstanceID: optionalID(params.InstanceID),
		TeamID: optionalID(params.TeamID), Outcome: (*string)(params.Outcome), FromTime: params.From, ToTime: params.To,
	}
	err := h.store.WithSnapshot(ctx, func(queries *dbgen.Queries) error {
		total, err := queries.CountAuditEntries(ctx, filter)
		if err != nil {
			return err
		}
		list.Total = int(total)
		rows, err := queries.ListAuditEntries(ctx, dbgen.ListAuditEntriesParams{
			Actor: filter.Actor, Action: filter.Action, TargetType: filter.TargetType, InstanceID: filter.InstanceID,
			TeamID: filter.TeamID, Outcome: filter.Outcome, FromTime: filter.FromTime, ToTime: filter.ToTime,
			Skip: int32(page.skip()), MaxRows: int32(page.size), //nolint:gosec // The contract limits both.
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			view, err := newAuditEntry(row)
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

func newAuditEntry(row dbgen.AuditLog) (apigen.AuditEntry, error) {
	view := apigen.AuditEntry{
		ID: parseID(row.ID), At: row.At, Action: row.Action, TargetType: row.TargetType, TargetID: parseOptionalID(row.TargetID),
		TargetName: row.TargetName, InstanceID: parseOptionalID(row.InstanceID), TeamID: parseOptionalID(row.TeamID),
		ClusterID: parseOptionalID(row.ClusterID), Outcome: apigen.AuditOutcome(row.Outcome), RequestID: row.RequestID,
	}
	view.Actor.ID, view.Actor.Email = parseOptionalID(row.ActorID), row.ActorEmail
	if row.SourceIP != nil {
		view.SourceIP = new(row.SourceIP.String())
	}
	if err := json.Unmarshal(row.Details, &view.Details); err != nil {
		return view, fmt.Errorf("audit entry %s: %w", row.ID, err)
	}
	return view, nil
}
