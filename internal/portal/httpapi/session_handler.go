package httpapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/instancespec"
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

// GetAuthConfig returns what a client needs to sign in.
func (h *sessionHandler) GetAuthConfig(
	context.Context, apigen.GetAuthConfigRequestObject,
) (apigen.GetAuthConfigResponseObject, error) {
	return apigen.GetAuthConfig200JSONResponse{
		IssuerURL: h.oidc.IssuerURL, CliClientID: h.oidc.CLIClientID, Audience: h.oidc.Audience, Scopes: h.oidc.Scopes,
	}, nil
}

// GetMe returns the calling user.
func (h *sessionHandler) GetMe(ctx context.Context, _ apigen.GetMeRequestObject) (apigen.GetMeResponseObject, error) {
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
		me.CsrfToken = new(caller.CSRFToken.Reveal())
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

// GetCapabilities returns what can be done to which instances (SPEC §6.11).
func (h *sessionHandler) GetCapabilities(
	context.Context, apigen.GetCapabilitiesRequestObject,
) (apigen.GetCapabilitiesResponseObject, error) {
	capabilities := apigen.GetCapabilities200JSONResponse{
		Engines: map[string]struct {
			Diagnostics []apigen.DiagnosticKind `json:"diagnostics"`
		}{},
		ResourceKinds: map[string]struct {
			Operations []apigen.OperationKind `json:"operations"`
		}{},
	}
	for _, name := range []instancespec.Engine{instancespec.EngineRedis, instancespec.EngineDragonfly} {
		entry := capabilities.Engines[string(name)]
		entry.Diagnostics = convert(engine.Diagnostics(name), func(d engine.Diagnostic) apigen.DiagnosticKind {
			return apigen.DiagnosticKind(d)
		})
		capabilities.Engines[string(name)] = entry
	}
	for _, kind := range []engine.ResourceKind{engine.KindRedisInstance, engine.KindRedisHARelease, engine.KindDragonfly} {
		entry := capabilities.ResourceKinds[string(kind)]
		entry.Operations = convert(engine.Operations(kind), func(o engine.Operation) apigen.OperationKind {
			return apigen.OperationKind(o)
		})
		capabilities.ResourceKinds[string(kind)] = entry
	}
	return capabilities, nil
}
