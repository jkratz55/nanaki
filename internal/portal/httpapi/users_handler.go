package httpapi

import (
	"context"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/teams"
)

// usersHandler shows the users and appoints administrators (SPEC §14.9).
type usersHandler struct {
	store  *db.Store
	access *access
}

// ListUsers returns one page of the users.
func (h *usersHandler) ListUsers(ctx context.Context, request apigen.ListUsersRequestObject) (apigen.ListUsersResponseObject, error) {
	if err := h.access.toRead(ctx, authz.UserManage, authz.Resource{}); err != nil {
		return nil, err
	}
	text := ""
	if request.Params.Q != nil {
		text = *request.Params.Q
	}
	page := newPaging(request.Params.Page, request.Params.PageSize)
	total, err := h.store.CountUsers(ctx, dbgen.CountUsersParams{Text: text, IsAdmin: request.Params.IsAdmin})
	if err != nil {
		return nil, err
	}
	rows, err := h.store.ListUsers(ctx, dbgen.ListUsersParams{
		Text: text, IsAdmin: request.Params.IsAdmin,
		Skip: int32(page.skip()), MaxRows: int32(page.size), //nolint:gosec // The contract limits both.
	})
	if err != nil {
		return nil, err
	}
	return apigen.ListUsers200JSONResponse{
		Items: convert(rows, func(row dbgen.ListUsersRow) apigen.User { return newUser(row.User, int(row.TeamCount)) }),
		Page:  page.number, PageSize: page.size, Total: int(total),
	}, nil
}

func newUser(row dbgen.User, teamCount int) apigen.User {
	return apigen.User{
		ID: parseID(row.ID), Email: row.Email, Name: row.DisplayName, IsAdmin: row.IsAdmin, Pending: row.Subject == nil,
		LastLoginAt: row.LastLoginAt, TeamCount: teamCount,
	}
}

// UpdateUser appoints or dismisses an administrator.
func (h *usersHandler) UpdateUser(
	ctx context.Context, request apigen.UpdateUserRequestObject,
) (apigen.UpdateUserResponseObject, error) {
	by, err := h.access.toChange(ctx, intent{
		permission: authz.UserManage, action: "user.update", target: audit.Target{Type: "user", ID: request.ID.String()},
	})
	if err != nil {
		return nil, err
	}
	user, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.User, error) {
		row, err := teams.SetAdmin(ctx, tx, by, request.ID.String(), request.Body.IsAdmin)
		if err != nil {
			return apigen.User{}, err
		}
		memberships, err := tx.ListTeamsOfUser(ctx, row.ID)
		return newUser(row, len(memberships)), err
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateUser200JSONResponse(user), nil
}
