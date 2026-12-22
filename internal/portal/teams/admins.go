package teams

import (
	"context"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// SetAdmin makes a user a platform administrator, or an ordinary user again.
// Administrators cannot do the latter to themselves, so that one always remains.
func SetAdmin(ctx context.Context, tx *db.Tx, by audit.Source, userID string, isAdmin bool) (dbgen.User, error) {
	user, err := tx.LockUser(ctx, userID)
	if user, err = edit.Found(user, err, "user"); err != nil {
		return user, err
	}
	if !isAdmin && userID == by.Actor.UserID {
		return user, problem.InvalidState("You cannot remove your own administrator role.")
	}
	return setAdmin(ctx, tx, by, user, isAdmin)
}

// AppointAdmin makes the user with this e-mail address a platform administrator. It may
// be somebody who has never signed in.
func AppointAdmin(ctx context.Context, tx *db.Tx, by audit.Source, email string) (dbgen.User, error) {
	if err := checkEmail(email); err != nil {
		return dbgen.User{}, err
	}
	user, err := tx.EnsureUser(ctx, dbgen.EnsureUserParams{ID: naming.NewID(), Email: email})
	if err != nil {
		return user, err
	}
	return setAdmin(ctx, tx, by, user, true)
}

func setAdmin(ctx context.Context, tx *db.Tx, by audit.Source, user dbgen.User, isAdmin bool) (dbgen.User, error) {
	if user.IsAdmin == isAdmin {
		return user, nil
	}
	updated, err := tx.SetUserAdmin(ctx, dbgen.SetUserAdminParams{ID: user.ID, IsAdmin: isAdmin})
	if err != nil {
		return updated, err
	}
	return updated, audit.Record(ctx, tx, by.Entry("user.update",
		audit.Target{Type: "user", ID: user.ID, Name: user.Email}, audit.Change("isAdmin", user.IsAdmin, isAdmin)))
}
