package auth

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

var today = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

func newTestUsers(t *testing.T, admins ...string) (*users, *clock.Fake) {
	t.Helper()
	now := clock.NewFake(today)
	return newUsers(dbtest.NewStore(t), admins, now, zaptest.NewLogger(t)), now
}

// execute changes the database behind the back of the code.
func execute(t *testing.T, store *db.Store, statement string, arguments ...any) {
	t.Helper()
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	_, err = connection.Exec(t.Context(), statement, arguments...)
	require.NoError(t, err)
}

func readUser(t *testing.T, u *users, subject string) dbgen.User {
	t.Helper()
	row, err := u.store.GetIdentityBySubject(t.Context(), dbgen.GetIdentityBySubjectParams{Subject: subject})
	require.NoError(t, err)
	return row.User
}

func TestUsers_Identify_CreatesAndUpdates(t *testing.T) {
	u, now := newTestUsers(t)
	first, err := u.identify(t.Context(), Claims{Subject: "1", Email: "ada@example.com", Name: "Ada", EmailVerified: true})
	require.NoError(t, err)
	assert.Equal(t, Identity{
		UserID: first.UserID, Email: "ada@example.com", Name: "Ada", Teams: map[string]TeamRole{}, Via: ViaBearer,
	}, first)
	assert.Equal(t, today, *readUser(t, u, "1").LastLoginAt)

	now.Advance(time.Minute)
	second, err := u.identify(t.Context(), Claims{Subject: "1", Email: "lovelace@example.com", Name: "Ada L.", EmailVerified: true})
	require.NoError(t, err)
	assert.Equal(t, first.UserID, second.UserID)
	assert.Equal(t, "lovelace@example.com", second.Email)
	assert.Equal(t, "Ada L.", second.Name)
}

func TestUsers_Identify_WritesOnlyWhenNecessary(t *testing.T) {
	u, now := newTestUsers(t)
	claims := Claims{Subject: "1", Email: "ada@example.com", Name: "Ada", EmailVerified: true}
	identify := func() time.Time {
		_, err := u.identify(t.Context(), claims)
		require.NoError(t, err)
		return *readUser(t, u, "1").LastLoginAt
	}
	assert.Equal(t, today, identify())
	now.Advance(loginResolution - time.Second)
	claims.Email = "ADA@example.com"
	assert.Equal(t, today, identify())
	now.Advance(time.Second)
	assert.Equal(t, today.Add(loginResolution), identify())
}

func TestUsers_Identify_ReturnsTheTeams(t *testing.T) {
	u, _ := newTestUsers(t)
	claims := Claims{Subject: "1", Email: "ada@example.com", EmailVerified: true}
	identity, err := u.identify(t.Context(), claims)
	require.NoError(t, err)
	member, owner := naming.NewID(), naming.NewID()
	for id, role := range map[string]string{member: "member", owner: "owner"} {
		execute(t, u.store, `INSERT INTO teams (id, slug, name) VALUES ($1, $2, 'A team')`, id, "team-"+role)
		execute(t, u.store, `INSERT INTO team_members (team_id, user_id, role) VALUES ($1, $2, $3)`, id, identity.UserID, role)
	}

	identity, err = u.identify(t.Context(), claims)

	require.NoError(t, err)
	assert.Equal(t, map[string]TeamRole{member: RoleMember, owner: RoleOwner}, identity.Teams)
}

func TestUsers_Identify_PlaceholderNeedsAVerifiedAddress(t *testing.T) {
	u, _ := newTestUsers(t)
	placeholder := naming.NewID()
	execute(t, u.store, `INSERT INTO users (id, email, display_name) VALUES ($1, 'ada@example.com', '')`, placeholder)

	_, err := u.identify(t.Context(), Claims{Subject: "impostor", Email: "ada@example.com"})
	require.ErrorIs(t, err, errUnverifiedEmail)

	identity, err := u.identify(t.Context(), Claims{Subject: "1", Email: "Ada@example.com", EmailVerified: true})
	require.NoError(t, err)
	assert.Equal(t, placeholder, identity.UserID)

	_, err = u.identify(t.Context(), Claims{Subject: "2", Email: "ada@example.com", EmailVerified: true})
	require.ErrorIs(t, err, errAccountConflict, "the account belongs to somebody now")
}

// Whoever is added to a team later is found by the address, whether they have signed in or
// not. So nobody may have an account with an address that could be somebody else's.
func TestUsers_Identify_RefusesUnverifiedAddresses(t *testing.T) {
	u, _ := newTestUsers(t, "admin@example.com")
	_, err := u.identify(t.Context(), Claims{Subject: "impostor", Email: "ada@example.com"})
	require.ErrorIs(t, err, errUnverifiedEmail)
	added, err := u.store.EnsureUser(t.Context(), dbgen.EnsureUserParams{ID: naming.NewID(), Email: "ada@example.com"})
	require.NoError(t, err)
	assert.Nil(t, added.Subject, "the address is still free")

	bob := Claims{Subject: "2", Email: "bob@example.com", EmailVerified: true}
	_, err = u.identify(t.Context(), bob)
	require.NoError(t, err)
	bob.Email, bob.EmailVerified = "admin@example.com", false
	_, err = u.identify(t.Context(), bob)
	require.ErrorIs(t, err, errUnverifiedEmail)
	user := readUser(t, u, "2")
	assert.Equal(t, "bob@example.com", user.Email)
	assert.False(t, user.IsAdmin)
}

func TestUsers_Identify_KeepsTheAddressIfTheNewOneIsTaken(t *testing.T) {
	u, now := newTestUsers(t)
	for _, claims := range []Claims{{Subject: "1", Email: "ada@example.com", EmailVerified: true}, {Subject: "2", Email: "bob@example.com", EmailVerified: true}} {
		_, err := u.identify(t.Context(), claims)
		require.NoError(t, err)
	}
	claims := Claims{Subject: "2", Email: "ada@example.com", Name: "Bob", EmailVerified: true}
	identity, err := u.identify(t.Context(), claims)
	require.NoError(t, err)
	assert.Equal(t, "bob@example.com", identity.Email)
	assert.Equal(t, "Bob", identity.Name)

	now.Advance(time.Minute)
	_, err = u.identify(t.Context(), claims)
	require.NoError(t, err)
	assert.Equal(t, today, *readUser(t, u, "2").LastLoginAt, "nothing to write")
}

func TestUsers_Identify_BootstrapAdmins(t *testing.T) {
	u, _ := newTestUsers(t, "Admin@example.com")
	claims := Claims{Subject: "1", Email: "admin@Example.com", EmailVerified: true}
	identity, err := u.identify(t.Context(), claims)
	require.NoError(t, err)
	assert.True(t, identity.IsAdmin)

	identity, err = u.identify(t.Context(), Claims{Subject: "2", Email: "bob@example.com", EmailVerified: true})
	require.NoError(t, err)
	assert.False(t, identity.IsAdmin)

	u.admins = nil
	identity, err = u.identify(t.Context(), claims)
	require.NoError(t, err)
	assert.True(t, identity.IsAdmin, "the role is taken away in the Portal")

	connection, err := u.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	var entries int
	require.NoError(t, connection.QueryRow(t.Context(),
		`SELECT count(*) FROM audit_log WHERE action = 'user.update' AND actor_email = 'system'`).Scan(&entries))
	assert.Equal(t, 1, entries)
}

func TestUsers_Identify_FirstRequestsAtTheSameTime(t *testing.T) {
	u, _ := newTestUsers(t)
	var requests sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		requests.Go(func() {
			identity, err := u.identify(t.Context(), Claims{Subject: "1", Email: "ada@example.com", EmailVerified: true})
			assert.NoError(t, err)
			ids[i] = identity.UserID
		})
	}
	requests.Wait()
	for _, id := range ids {
		assert.Equal(t, ids[0], id)
	}
}
