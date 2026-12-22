package teams

import (
	"context"
	"regexp"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

const maxEmailLength = 254

// emailPattern is that of the API, without control characters. The identity provider
// knows which addresses exist.
var emailPattern = regexp.MustCompile(`^[^@\s\pC]+@[^@\s\pC]+$`)

// Authority is with what right the members of a team are changed.
type Authority int

// Authorities.
const (
	// AsOwner may not leave the team without an owner.
	AsOwner Authority = iota
	// AsAdmin may.
	AsAdmin
)

// AddMember gives the user with this e-mail address a role in the team, whether or not
// they have one already. Somebody who has never signed in becomes a user who takes over
// the account when they do (SPEC §13.3.3).
func AddMember(
	ctx context.Context, tx *db.Tx, by audit.Source, authority Authority, teamID, email string, role auth.TeamRole,
) (dbgen.ListTeamMembersRow, error) {
	if err := checkEmail(email); err != nil {
		return dbgen.ListTeamMembersRow{}, err
	}
	team, err := lockTeam(ctx, tx, teamID)
	if err != nil {
		return dbgen.ListTeamMembersRow{}, err
	}
	user, err := tx.EnsureUser(ctx, dbgen.EnsureUserParams{ID: naming.NewID(), Email: email})
	if err != nil {
		return dbgen.ListTeamMembersRow{}, err
	}
	members, err := listMembers(ctx, tx, teamID)
	if err != nil {
		return dbgen.ListTeamMembersRow{}, err
	}
	return members.setRole(ctx, tx, by, authority, team, user, role)
}

// ChangeRole changes the role of a member.
func ChangeRole(
	ctx context.Context, tx *db.Tx, by audit.Source, authority Authority, teamID, userID string, role auth.TeamRole,
) (dbgen.ListTeamMembersRow, error) {
	team, err := lockTeam(ctx, tx, teamID)
	if err != nil {
		return dbgen.ListTeamMembersRow{}, err
	}
	members, err := listMembers(ctx, tx, teamID)
	if err != nil {
		return dbgen.ListTeamMembersRow{}, err
	}
	member, found := members[userID]
	if !found {
		return dbgen.ListTeamMembersRow{}, problem.NotFound("member")
	}
	return members.setRole(ctx, tx, by, authority, team, member.User, role)
}

// RemoveMember removes a member from the team.
func RemoveMember(
	ctx context.Context, tx *db.Tx, by audit.Source, authority Authority, teamID, userID string,
) error {
	team, err := lockTeam(ctx, tx, teamID)
	if err != nil {
		return err
	}
	members, err := listMembers(ctx, tx, teamID)
	if err != nil {
		return err
	}
	member, found := members[userID]
	if !found {
		return problem.NotFound("member")
	}
	if err := members.checkOwnerRemains(authority, userID); err != nil {
		return err
	}
	if err := tx.DeleteTeamMember(ctx, dbgen.DeleteTeamMemberParams{TeamID: teamID, UserID: userID}); err != nil {
		return err
	}
	return recordTeam(ctx, tx, by, "team.remove_member", team,
		audit.Value("member", member.User.Email), audit.Value("role", member.Role))
}

func checkEmail(email string) error {
	if !emailPattern.MatchString(email) || len(email) > maxEmailLength {
		return problem.Invalid(instancespec.FieldError{
			Field: "email", Code: problem.FieldInvalid, Message: "must be an e-mail address",
		})
	}
	return nil
}

// roster is the members of a team by user ID. The team's row must be locked, so that
// they do not change.
type roster map[string]dbgen.ListTeamMembersRow

func listMembers(ctx context.Context, tx *db.Tx, teamID string) (roster, error) {
	rows, err := tx.ListTeamMembers(ctx, teamID)
	if err != nil {
		return nil, err
	}
	members := make(roster, len(rows))
	for _, row := range rows {
		members[row.User.ID] = row
	}
	return members, nil
}

// setRole adds a member or changes their role.
func (r roster) setRole(
	ctx context.Context, tx *db.Tx, by audit.Source, authority Authority, team dbgen.Team, user dbgen.User, role auth.TeamRole,
) (dbgen.ListTeamMembersRow, error) {
	updated := dbgen.ListTeamMembersRow{User: user, Role: string(role)}
	if role != auth.RoleMember && role != auth.RoleOwner {
		return updated, problem.Invalid(instancespec.FieldError{
			Field: "role", Code: problem.FieldInvalid, Message: "must be member or owner",
		})
	}
	before, isMember := r[user.ID]
	if isMember && before.Role == updated.Role {
		return updated, nil
	}
	if role != auth.RoleOwner {
		if err := r.checkOwnerRemains(authority, user.ID); err != nil {
			return updated, err
		}
	}
	params := dbgen.UpsertTeamMemberParams{TeamID: team.ID, UserID: user.ID, Role: updated.Role}
	if by.Actor.UserID != "" {
		params.AddedBy = &by.Actor.UserID
	}
	if err := tx.UpsertTeamMember(ctx, params); err != nil {
		return updated, err
	}
	member := audit.Value("member", user.Email)
	if isMember {
		return updated, recordTeam(ctx, tx, by, "team.change_role", team, member, audit.Change("role", before.Role, updated.Role))
	}
	return updated, recordTeam(ctx, tx, by, "team.add_member", team, member, audit.Value("role", updated.Role))
}

// checkOwnerRemains refuses to take the role from a team's last owner, unless an
// administrator does it.
func (r roster) checkOwnerRemains(authority Authority, userID string) error {
	if authority == AsAdmin || r[userID].Role != string(auth.RoleOwner) {
		return nil
	}
	for id, member := range r {
		if id != userID && member.Role == string(auth.RoleOwner) {
			return nil
		}
	}
	return problem.InvalidState("The team needs an owner. Make somebody else an owner first, or ask an administrator.")
}
