package httpapi

import (
	"context"

	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
	"github.com/jkratz55/nanaki/internal/portal/teams"
)

// teamsHandler manages teams and their members (SPEC §14.8).
type teamsHandler struct {
	store  *db.Store
	access *access
}

// ListTeams returns the teams of the caller, or all of them to administrators.
func (h *teamsHandler) ListTeams(ctx context.Context, _ apigen.ListTeamsRequestObject) (apigen.ListTeamsResponseObject, error) {
	caller, ok := auth.CallerFrom(ctx)
	if !ok {
		return nil, auth.ErrUnauthenticated
	}
	rows, err := h.store.ListTeams(ctx, dbgen.ListTeamsParams{ViewerID: caller.UserID, Everything: caller.IsAdmin})
	if err != nil {
		return nil, err
	}
	return apigen.ListTeams200JSONResponse{
		Items: convert(rows, newTeam), Page: 1, PageSize: len(rows), Total: len(rows),
	}, nil
}

func newTeam(row dbgen.ListTeamsRow) apigen.Team {
	team := apigen.Team{
		ID: parseID(row.Team.ID), Slug: row.Team.Slug, Name: row.Team.Name, Active: row.Team.Active,
		MemberCount: int(row.MemberCount), InstanceCount: int(row.InstanceCount), MyRole: (*apigen.TeamRole)(row.ViewerRole),
	}
	if row.Team.DefaultCostCenterID != nil {
		team.DefaultCostCenter = &apigen.CostCenterRef{
			ID: parseID(*row.Team.DefaultCostCenterID), Code: *row.CostCenterCode, Name: *row.CostCenterName,
		}
	}
	return team
}

// GetTeam returns a team with its members.
func (h *teamsHandler) GetTeam(ctx context.Context, request apigen.GetTeamRequestObject) (apigen.GetTeamResponseObject, error) {
	if err := h.access.toRead(ctx, authz.TeamRead, authz.Resource{TeamID: request.ID.String()}); err != nil {
		return nil, err
	}
	team, err := readTeam(ctx, h.store.Queries, request.ID.String())
	if err != nil {
		return nil, err
	}
	return apigen.GetTeam200JSONResponse{TeamResponseJSONResponse: team}, nil
}

// readTeam returns a team as the caller sees it.
func readTeam(ctx context.Context, queries *dbgen.Queries, id string) (apigen.TeamResponseJSONResponse, error) {
	caller, _ := auth.CallerFrom(ctx)
	rows, err := queries.ListTeams(ctx, dbgen.ListTeamsParams{ViewerID: caller.UserID, Everything: true, ID: &id})
	if err != nil {
		return apigen.TeamResponseJSONResponse{}, err
	}
	if len(rows) == 0 {
		return apigen.TeamResponseJSONResponse{}, problem.NotFound("team")
	}
	members, err := queries.ListTeamMembers(ctx, id)
	if err != nil {
		return apigen.TeamResponseJSONResponse{}, err
	}
	team := newTeam(rows[0])
	return apigen.TeamResponseJSONResponse{
		ID: team.ID, Slug: team.Slug, Name: team.Name, Active: team.Active, DefaultCostCenter: team.DefaultCostCenter,
		MemberCount: team.MemberCount, InstanceCount: team.InstanceCount, MyRole: team.MyRole,
		Members: convert(members, func(row dbgen.ListTeamMembersRow) apigen.TeamMember { return apigen.TeamMember(newTeamMember(row)) }),
	}, nil
}

func newTeamMember(row dbgen.ListTeamMembersRow) apigen.TeamMemberResponseJSONResponse {
	return apigen.TeamMemberResponseJSONResponse{
		UserID: parseID(row.User.ID), Email: row.User.Email, Name: row.User.DisplayName, Role: apigen.TeamRole(row.Role),
		Pending: row.User.Subject == nil,
	}
}

// intent returns the wish to change a team.
func (h *teamsHandler) intent(permission authz.Action, action string, id uuid.UUID) intent {
	return intent{
		permission: permission, resource: authz.Resource{TeamID: id.String()},
		action: action, target: audit.Target{Type: "team", ID: id.String()},
	}
}

// CreateTeam adds a team.
func (h *teamsHandler) CreateTeam(
	ctx context.Context, request apigen.CreateTeamRequestObject,
) (apigen.CreateTeamResponseObject, error) {
	by, err := h.access.toChange(ctx, intent{
		permission: authz.TeamManage, action: "team.create", target: audit.Target{Type: "team", Name: request.Body.Slug},
	})
	if err != nil {
		return nil, err
	}
	input := teams.TeamInput{Slug: &request.Body.Slug, Name: &request.Body.Name}
	if id := request.Body.DefaultCostCenterID; id != nil {
		input.DefaultCostCenterID = nullable.NewNullableWithValue(id.String())
	}
	team, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.TeamResponseJSONResponse, error) {
		created, err := teams.CreateTeam(ctx, tx, by, input)
		if err != nil {
			return apigen.TeamResponseJSONResponse{}, err
		}
		return readTeam(ctx, tx.Queries, created.ID)
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateTeam201JSONResponse{TeamResponseJSONResponse: team}, nil
}

// UpdateTeam changes a team.
func (h *teamsHandler) UpdateTeam(
	ctx context.Context, request apigen.UpdateTeamRequestObject,
) (apigen.UpdateTeamResponseObject, error) {
	by, err := h.access.toChange(ctx, h.intent(authz.TeamManage, "team.update", request.ID))
	if err != nil {
		return nil, err
	}
	input := teams.TeamInput{Name: request.Body.Name, Active: request.Body.Active}
	if id := request.Body.DefaultCostCenterID; id.IsNull() {
		input.DefaultCostCenterID = nullable.NewNullNullable[string]()
	} else if id.IsSpecified() {
		input.DefaultCostCenterID = nullable.NewNullableWithValue(id.MustGet().String())
	}
	team, err := db.InTx(ctx, h.store, func(tx *db.Tx) (apigen.TeamResponseJSONResponse, error) {
		if _, err := teams.UpdateTeam(ctx, tx, by, request.ID.String(), input); err != nil {
			return apigen.TeamResponseJSONResponse{}, err
		}
		return readTeam(ctx, tx.Queries, request.ID.String())
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateTeam200JSONResponse{TeamResponseJSONResponse: team}, nil
}

// authorityOf returns with what right the caller changes the members of a team.
func authorityOf(ctx context.Context) teams.Authority {
	if caller, _ := auth.CallerFrom(ctx); caller.IsAdmin {
		return teams.AsAdmin
	}
	return teams.AsOwner
}

// AddTeamMember gives somebody a role in a team.
func (h *teamsHandler) AddTeamMember(
	ctx context.Context, request apigen.AddTeamMemberRequestObject,
) (apigen.AddTeamMemberResponseObject, error) {
	by, err := h.access.toChange(ctx, h.intent(authz.TeamManageMembers, "team.add_member", request.ID))
	if err != nil {
		return nil, err
	}
	member, err := db.InTx(ctx, h.store, func(tx *db.Tx) (dbgen.ListTeamMembersRow, error) {
		return teams.AddMember(ctx, tx, by, authorityOf(ctx), request.ID.String(), request.Body.Email, auth.TeamRole(request.Body.Role))
	})
	if err != nil {
		return nil, err
	}
	return apigen.AddTeamMember200JSONResponse{TeamMemberResponseJSONResponse: newTeamMember(member)}, nil
}

// UpdateTeamMember changes the role of a member.
func (h *teamsHandler) UpdateTeamMember(
	ctx context.Context, request apigen.UpdateTeamMemberRequestObject,
) (apigen.UpdateTeamMemberResponseObject, error) {
	by, err := h.access.toChange(ctx, h.intent(authz.TeamManageMembers, "team.change_role", request.ID))
	if err != nil {
		return nil, err
	}
	member, err := db.InTx(ctx, h.store, func(tx *db.Tx) (dbgen.ListTeamMembersRow, error) {
		return teams.ChangeRole(
			ctx, tx, by, authorityOf(ctx), request.ID.String(), request.UserID.String(), auth.TeamRole(request.Body.Role))
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateTeamMember200JSONResponse{TeamMemberResponseJSONResponse: newTeamMember(member)}, nil
}

// RemoveTeamMember removes a member.
func (h *teamsHandler) RemoveTeamMember(
	ctx context.Context, request apigen.RemoveTeamMemberRequestObject,
) (apigen.RemoveTeamMemberResponseObject, error) {
	by, err := h.access.toChange(ctx, h.intent(authz.TeamManageMembers, "team.remove_member", request.ID))
	if err != nil {
		return nil, err
	}
	err = h.store.WithTx(ctx, func(tx *db.Tx) error {
		return teams.RemoveMember(ctx, tx, by, authorityOf(ctx), request.ID.String(), request.UserID.String())
	})
	if err != nil {
		return nil, err
	}
	return apigen.RemoveTeamMember204Response{}, nil
}
