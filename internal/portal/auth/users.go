package auth

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// loginResolution is how exactly the last login of callers with tokens is known.
// Otherwise each of their requests would write to the database.
const loginResolution = 5 * time.Minute

// errUnverifiedEmail means that the identity provider does not vouch for the address.
var errUnverifiedEmail = errors.New("the e-mail address is not verified")

// errAccountConflict means that a new user has the e-mail address of an existing one.
var errAccountConflict = errors.New("another account has this e-mail address")

// users keeps the table of users in line with the identity provider (SPEC §13.3.3).
type users struct {
	store  *db.Store
	admins []string // e-mail addresses in lower case
	clock  clock.Clock
	logger *zap.Logger
}

func newUsers(store *db.Store, bootstrapAdmins []string, now clock.Clock, logger *zap.Logger) *users {
	admins := make([]string, len(bootstrapAdmins))
	for i, address := range bootstrapAdmins {
		admins[i] = strings.ToLower(address)
	}
	return &users{store: store, admins: admins, clock: now, logger: logger}
}

// identify returns the identity of a caller with a token, creating or updating the
// user if necessary.
func (u *users) identify(ctx context.Context, claims Claims) (Identity, error) {
	if !claims.EmailVerified {
		return Identity{}, errUnverifiedEmail
	}
	key := dbgen.GetIdentityBySubjectParams{Subject: claims.Subject, Email: claims.Email}
	row, err := u.store.GetIdentityBySubject(ctx, key)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, err
	}
	if err == nil && u.isCurrent(row, claims) {
		return newIdentity(row.User, row.TeamIds, row.Roles, ViaBearer), nil
	}
	err = u.store.WithTx(ctx, func(tx *db.Tx) error {
		if _, err := u.resolve(ctx, tx, claims); err != nil {
			return err
		}
		row, err = tx.GetIdentityBySubject(ctx, key)
		return err
	})
	if err != nil {
		return Identity{}, err
	}
	return newIdentity(row.User, row.TeamIds, row.Roles, ViaBearer), nil
}

// isCurrent reports whether the row says what claims say, so that nothing has to be
// written. An address that another user has cannot be written.
func (u *users) isCurrent(row dbgen.GetIdentityBySubjectRow, claims Claims) bool {
	user := row.User
	return user.DisplayName == claims.displayName() &&
		user.IsAdmin == u.shouldBeAdmin(user, claims) &&
		(strings.EqualFold(user.Email, claims.Email) || row.EmailTaken) &&
		user.LastLoginAt != nil && u.clock.Now().Sub(*user.LastLoginAt) < loginResolution
}

// resolve finds or creates the user, and brings the row up to date. The address must be
// verified: people are added to teams and made administrators by their address, so somebody
// who could enter a colleague's would get what is meant for the colleague, now or later.
func (u *users) resolve(ctx context.Context, tx *db.Tx, claims Claims) (dbgen.User, error) {
	if !claims.EmailVerified {
		return dbgen.User{}, errUnverifiedEmail
	}
	user, err := u.findOrCreate(ctx, tx, claims)
	if err != nil {
		return dbgen.User{}, err
	}
	admin := u.shouldBeAdmin(user, claims)
	if admin && !user.IsAdmin {
		if err := recordNewAdmin(ctx, tx, user); err != nil {
			return dbgen.User{}, err
		}
	}
	updated, err := tx.UpdateUserFromLogin(ctx, dbgen.UpdateUserFromLoginParams{
		ID: user.ID, Email: claims.Email, DisplayName: claims.displayName(), IsAdmin: admin, Now: u.clock.Now(),
	})
	if err == nil && !strings.EqualFold(updated.Email, claims.Email) {
		u.logger.Warn("user keeps their old e-mail address: another user has the new one", logging.UserID(user.ID))
	}
	return updated, err
}

// findOrCreate identifies users by their subject. The e-mail address only counts for a
// user who was added to a team before their first login.
func (u *users) findOrCreate(ctx context.Context, tx *db.Tx, claims Claims) (dbgen.User, error) {
	user, err := tx.LockUserBySubject(ctx, claims.Subject)
	if !errors.Is(err, pgx.ErrNoRows) {
		return user, err
	}
	user, err = tx.ClaimUser(ctx, dbgen.ClaimUserParams{Subject: claims.Subject, Email: claims.Email})
	if !errors.Is(err, pgx.ErrNoRows) {
		return user, err
	}
	user, err = tx.InsertUser(ctx, dbgen.InsertUserParams{
		ID: naming.NewID(), Subject: claims.Subject, Email: claims.Email, DisplayName: claims.displayName(),
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		return user, err
	}
	// Either another request has just created the user, or the address is taken.
	user, err = tx.LockUserBySubject(ctx, claims.Subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return dbgen.User{}, errAccountConflict
	}
	return user, err
}

// shouldBeAdmin applies auth.bootstrapAdmins. It never takes the role away, because
// administrators can also be appointed in the Portal.
func (u *users) shouldBeAdmin(user dbgen.User, claims Claims) bool {
	return user.IsAdmin || slices.Contains(u.admins, strings.ToLower(claims.Email))
}

func recordNewAdmin(ctx context.Context, tx *db.Tx, user dbgen.User) error {
	return audit.Record(ctx, tx, audit.Entry{
		Actor: audit.System, Action: "user.update", Target: audit.Target{Type: "user", ID: user.ID, Name: user.Email},
		Details: []audit.Detail{audit.Change("isAdmin", false, true), audit.Value("reason", "auth.bootstrapAdmins")},
	})
}
