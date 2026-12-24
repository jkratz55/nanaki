package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/secret"
)

const (
	// touchInterval is how exactly it is known when a session was last used.
	touchInterval = time.Minute
	// loginTTL is how long a login may take.
	loginTTL = 10 * time.Minute

	cleanupInterval = 5 * time.Minute
)

// sessions keeps browser sessions (SPEC §13.3.1). The database holds only a hash of
// the cookie's value, so that reading the database does not let anybody in.
type sessions struct {
	store    *db.Store
	settings config.SessionConfig
	clock    clock.Clock
}

// randomToken returns 256 random bits that are safe in URLs and cookies.
func randomToken() string {
	random := make([]byte, 32)
	_, _ = rand.Read(random) // Never fails; it would end the process instead.
	return base64.RawURLEncoding.EncodeToString(random)
}

func hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// create starts a session and returns the value for its cookie.
func (s *sessions) create(ctx context.Context, tx *db.Tx, userID, idToken string) (token string, err error) {
	now := s.clock.Now()
	token = randomToken()
	return token, tx.InsertSession(ctx, dbgen.InsertSessionParams{
		IDHash: hash(token), UserID: userID, CSRFToken: randomToken(), IDToken: idToken,
		Now: now, ExpiresAt: now.Add(s.settings.AbsoluteTTL),
	})
}

// find returns the caller to whom the session belongs, or ErrUnauthenticated if it does
// not exist or has expired.
func (s *sessions) find(ctx context.Context, token string) (Caller, error) {
	caller, lastSeen, err := s.look(ctx, token)
	if err != nil {
		return Caller{}, err
	}
	if now := s.clock.Now(); now.Sub(lastSeen) >= touchInterval {
		if err := s.store.TouchSession(ctx, dbgen.TouchSessionParams{IDHash: caller.session, Now: now}); err != nil {
			return Caller{}, err
		}
	}
	return caller, nil
}

// look is find without counting as a use of the session. It also returns when that was
// last used.
func (s *sessions) look(ctx context.Context, token string) (caller Caller, lastSeen time.Time, err error) {
	now, key := s.clock.Now(), hash(token)
	row, err := s.store.GetIdentityBySession(ctx, dbgen.GetIdentityBySessionParams{
		IDHash: key, Now: now, IdleSince: now.Add(-s.settings.IdleTTL),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Caller{}, time.Time{}, ErrUnauthenticated
	}
	if err != nil {
		return Caller{}, time.Time{}, err
	}
	return Caller{
		Identity: newIdentity(row.User, row.TeamIds, row.Roles, ViaSession), CSRFToken: secret.New(row.CSRFToken), session: key,
	}, row.LastSeenAt, nil
}

// cookie returns the cookie for a session, or the one that removes it if token is
// empty.
func (s *sessions) cookie(token string) *http.Cookie {
	cookie := &http.Cookie{ //nolint:gosec // Secure is off only in devMode; the configuration sees to that.
		Name: s.settings.CookieName, Value: token, Path: "/",
		HttpOnly: true, Secure: s.settings.SecureCookie, SameSite: http.SameSiteLaxMode,
	}
	if token == "" {
		cookie.MaxAge = -1
	}
	return cookie
}

// cleanUp deletes what has expired.
func (s *sessions) cleanUp(ctx context.Context) error {
	now := s.clock.Now()
	_, sessionsErr := s.store.DeleteExpiredSessions(ctx, dbgen.DeleteExpiredSessionsParams{
		Now: now, IdleSince: now.Add(-s.settings.IdleTTL),
	})
	_, loginsErr := s.store.DeleteExpiredLoginStates(ctx, now)
	return errors.Join(sessionsErr, loginsErr)
}
