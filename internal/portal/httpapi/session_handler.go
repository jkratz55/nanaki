package httpapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

// sessionHandler handles what is about the caller (SPEC §14.2).
type sessionHandler struct {
	store *db.Store
	oidc  config.OIDCConfig
}

func (h *sessionHandler) getAuthConfig(
	context.Context, apigen.GetAuthConfigRequestObject,
) (apigen.GetAuthConfigResponseObject, error) {
	return apigen.GetAuthConfig200JSONResponse{
		IssuerURL: h.oidc.IssuerURL, CliClientID: h.oidc.CLIClientID, Audience: h.oidc.Audience, Scopes: h.oidc.Scopes,
	}, nil
}

func (h *sessionHandler) getMe(ctx context.Context, _ apigen.GetMeRequestObject) (apigen.GetMeResponseObject, error) {
	caller, ok := auth.CallerFrom(ctx)
	if !ok {
		return nil, auth.ErrUnauthenticated
	}
	id, err := uuid.Parse(caller.UserID)
	if err != nil {
		return nil, err
	}
	teams, err := h.store.ListTeamsOfUser(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	me := apigen.Me{}
	me.User.ID, me.User.Email, me.User.Name, me.User.IsAdmin = id, caller.Email, caller.Name, caller.IsAdmin
	if caller.Via == auth.ViaSession {
		me.CsrfToken = &caller.CSRFToken
	}
	me.Teams = make([]struct {
		ID   uuid.UUID       `json:"id"`
		Name string          `json:"name"`
		Role apigen.TeamRole `json:"role"`
		Slug string          `json:"slug"`
	}, len(teams))
	for i, team := range teams {
		if me.Teams[i].ID, err = uuid.Parse(team.ID); err != nil {
			return nil, err
		}
		me.Teams[i].Name, me.Teams[i].Slug, me.Teams[i].Role = team.Name, team.Slug, apigen.TeamRole(team.Role)
	}
	return apigen.GetMe200JSONResponse(me), nil
}
