package teams

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func addMember(t *testing.T, store *db.Store, teamID, email string, role auth.TeamRole) (userID string) {
	t.Helper()
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		member, err := AddMember(t.Context(), tx, by, AsOwner, teamID, email, role)
		userID = member.User.ID
		return err
	}))
	return userID
}

func roles(t *testing.T, store *db.Store, teamID string) map[string]string {
	t.Helper()
	rows, err := store.ListTeamMembers(t.Context(), teamID)
	require.NoError(t, err)
	result := map[string]string{}
	for _, row := range rows {
		result[row.User.Email] = row.Role
	}
	return result
}

func TestChangeRole(t *testing.T) {
	store := dbtest.NewStore(t)
	team, err := createTeam(t, store, TeamInput{Slug: new("a"), Name: new("A")})
	require.NoError(t, err)
	ada := addMember(t, store, team.ID, "ada@example.com", auth.RoleOwner)
	bob := addMember(t, store, team.ID, "bob@example.com", auth.RoleMember)
	assert.Equal(t, bob, addMember(t, store, team.ID, "BOB@example.com", auth.RoleMember), "again")
	assert.Equal(t, map[string]string{"ada@example.com": "owner", "bob@example.com": "member"}, roles(t, store, team.ID))

	inTx := func(change func(tx *db.Tx) error) error { return store.WithTx(t.Context(), change) }
	changeRole := func(authority Authority, user string, role auth.TeamRole) error {
		return inTx(func(tx *db.Tx) error {
			_, err := ChangeRole(t.Context(), tx, by, authority, team.ID, user, role)
			return err
		})
	}
	remove := func(authority Authority, user string) error {
		return inTx(func(tx *db.Tx) error { return RemoveMember(t.Context(), tx, by, authority, team.ID, user) })
	}
	requireProblem(t, remove(AsOwner, ada), problem.CodeInvalidState)
	requireProblem(t, changeRole(AsOwner, ada, auth.RoleMember), problem.CodeInvalidState)
	requireProblem(t, inTx(func(tx *db.Tx) error {
		_, err := AddMember(t.Context(), tx, by, AsOwner, team.ID, "ada@example.com", auth.RoleMember)
		return err
	}), problem.CodeInvalidState)
	requireProblem(t, changeRole(AsOwner, bob, "boss"), problem.CodeInvalid, "role invalid_value")
	requireProblem(t, changeRole(AsOwner, naming.NewID(), auth.RoleMember), problem.CodeNotFound)
	requireProblem(t, remove(AsOwner, naming.NewID()), problem.CodeNotFound)

	require.NoError(t, changeRole(AsOwner, bob, auth.RoleOwner))
	require.NoError(t, changeRole(AsOwner, ada, auth.RoleMember))
	require.NoError(t, remove(AsOwner, ada))
	require.NoError(t, remove(AsAdmin, bob), "administrators may remove the last owner")
	assert.Empty(t, roles(t, store, team.ID))
}

func TestAddMember_RefusesNonsense(t *testing.T) {
	store := dbtest.NewStore(t)
	for _, email := range []string{"", "ada", "ada@", "a b@example.com", "ada@example.com\n", "ada\x00@example.com"} {
		err := store.WithTx(t.Context(), func(tx *db.Tx) error {
			_, err := AddMember(t.Context(), tx, by, AsAdmin, naming.NewID(), email, auth.RoleMember)
			return err
		})
		requireProblem(t, err, problem.CodeInvalid, "email invalid_value")
	}
}

func TestRemoveMember_TwoOwnersLeaveAtTheSameTime(t *testing.T) {
	store := dbtest.NewStore(t)
	for range 5 {
		team, err := createTeam(t, store, TeamInput{Slug: new("t-" + naming.NewID()), Name: new("A")})
		require.NoError(t, err)
		owners := []string{
			addMember(t, store, team.ID, "ada@example.com", auth.RoleOwner),
			addMember(t, store, team.ID, "bob@example.com", auth.RoleOwner),
		}
		var requests sync.WaitGroup
		for _, owner := range owners {
			requests.Go(func() {
				_ = store.WithTx(t.Context(), func(tx *db.Tx) error {
					return RemoveMember(t.Context(), tx, by, AsOwner, team.ID, owner)
				})
			})
		}
		requests.Wait()
		assert.Len(t, roles(t, store, team.ID), 1)
	}
}
