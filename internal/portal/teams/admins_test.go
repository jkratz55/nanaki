package teams

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func TestSetAdmin(t *testing.T) {
	store := dbtest.NewStore(t)
	appoint := func(email string) (user dbgen.User, err error) {
		err = store.WithTx(t.Context(), func(tx *db.Tx) (err error) {
			user, err = AppointAdmin(t.Context(), tx, by, email)
			return err
		})
		return user, err
	}
	ada, err := appoint("ada@example.com")
	require.NoError(t, err)
	assert.True(t, ada.IsAdmin)
	again, err := appoint("ADA@example.com")
	require.NoError(t, err)
	assert.Equal(t, ada.ID, again.ID)
	_, err = appoint("nonsense")
	requireProblem(t, err, problem.CodeInvalid, "email invalid_value")
	bob, err := appoint("bob@example.com")
	require.NoError(t, err)

	set := func(actor, user string, isAdmin bool) error {
		source := audit.Source{Actor: audit.Actor{UserID: actor, Email: "someone@example.com"}}
		return store.WithTx(t.Context(), func(tx *db.Tx) error {
			_, err := SetAdmin(t.Context(), tx, source, user, isAdmin)
			return err
		})
	}
	requireProblem(t, set(ada.ID, ada.ID, false), problem.CodeInvalidState)
	require.NoError(t, set(ada.ID, bob.ID, false))
	requireProblem(t, set(ada.ID, naming.NewID(), true), problem.CodeNotFound)
	admins, err := store.ListAdmins(t.Context())
	require.NoError(t, err)
	require.Len(t, admins, 1)
	assert.Equal(t, ada.ID, admins[0].ID)
}
