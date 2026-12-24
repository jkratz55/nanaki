package auth

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// startSession returns sessions with one session of a new user.
func startSession(t *testing.T) (s *sessions, now *clock.Fake, token string) {
	t.Helper()
	u, now := newTestUsers(t)
	s = &sessions{store: u.store, settings: config.Default().Auth.Session, clock: now}
	require.NoError(t, u.store.WithTx(t.Context(), func(tx *db.Tx) error {
		user, err := u.resolve(t.Context(), tx, Claims{Subject: "1", Email: "ada@example.com", EmailVerified: true})
		if err != nil {
			return err
		}
		token, err = s.create(t.Context(), tx, user.ID, "id-token")
		return err
	}))
	return s, now, token
}

func TestSessions_Find(t *testing.T) {
	s, _, token := startSession(t)

	caller, err := s.find(t.Context(), token)
	require.NoError(t, err)
	assert.Equal(t, "ada@example.com", caller.Email)
	assert.Equal(t, ViaSession, caller.Via)
	assert.False(t, caller.CSRFToken.IsEmpty())
	assert.NotEqual(t, token, caller.CSRFToken.Reveal())

	_, err = s.find(t.Context(), string(hash(token)))
	require.ErrorIs(t, err, ErrUnauthenticated, "what the database holds must not open the session")
}

func TestSessions_Find_EndsWhenIdle(t *testing.T) {
	s, now, token := startSession(t)
	now.Advance(s.settings.IdleTTL - time.Second)
	_, err := s.find(t.Context(), token)
	require.NoError(t, err)
	now.Advance(s.settings.IdleTTL - time.Second)
	_, err = s.find(t.Context(), token)
	require.NoError(t, err, "it was used in between")
	now.Advance(s.settings.IdleTTL)
	_, err = s.find(t.Context(), token)
	require.ErrorIs(t, err, ErrUnauthenticated)
}

func TestSessions_Find_EndsEvenIfUsed(t *testing.T) {
	s, now, token := startSession(t)
	for range int(s.settings.AbsoluteTTL/time.Hour) - 1 {
		now.Advance(time.Hour)
		_, err := s.find(t.Context(), token)
		require.NoError(t, err)
	}
	now.Advance(time.Hour)
	_, err := s.find(t.Context(), token)
	require.ErrorIs(t, err, ErrUnauthenticated)
}

func TestSessions_Find_WritesAtMostOncePerMinute(t *testing.T) {
	s, now, token := startSession(t)
	lastSeen := func() time.Time {
		_, err := s.find(t.Context(), token)
		require.NoError(t, err)
		row, err := s.store.GetIdentityBySession(t.Context(), dbgen.GetIdentityBySessionParams{IDHash: hash(token), Now: today})
		require.NoError(t, err)
		return row.LastSeenAt
	}
	now.Advance(touchInterval - time.Second)
	assert.Equal(t, today, lastSeen())
	now.Advance(time.Second)
	assert.Equal(t, today.Add(touchInterval), lastSeen())
}

func TestSessions_Cookie(t *testing.T) {
	s := &sessions{settings: config.Default().Auth.Session}
	cookie := s.cookie("value")
	assert.Equal(t, "nanaki_session=value; Path=/; HttpOnly; Secure; SameSite=Lax", cookie.String())
	assert.Equal(t, "nanaki_session=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Lax", s.cookie("").String())
	assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
}

func TestSessions_CleanUp(t *testing.T) {
	s, now, token := startSession(t)
	for state, age := range map[string]time.Duration{"old": loginTTL, "new": 0} {
		require.NoError(t, s.store.InsertLoginState(t.Context(), dbgen.InsertLoginStateParams{
			State: state, ReturnTo: "/", ExpiresAt: now.Now().Add(loginTTL - age),
		}))
	}
	require.NoError(t, s.cleanUp(t.Context()))
	_, err := s.find(t.Context(), token)
	require.NoError(t, err)
	_, err = s.store.TakeLoginState(t.Context(), "old")
	require.Error(t, err)
	_, err = s.store.TakeLoginState(t.Context(), "new")
	require.NoError(t, err)

	now.Advance(s.settings.IdleTTL)
	require.NoError(t, s.cleanUp(t.Context()))
	_, err = s.store.DeleteSession(t.Context(), hash(token))
	require.Error(t, err, "it is gone already")
}
