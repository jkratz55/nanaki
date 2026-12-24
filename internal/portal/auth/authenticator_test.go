package auth

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/auth/authtest"
	"github.com/jkratz55/nanaki/internal/portal/config"
)

func TestAuthenticator_Middleware_CSRF(t *testing.T) {
	p, browser := newPortal(t), newBrowser(t)
	p.send(t, browser, http.MethodGet, p.url+"/auth/login", nil)
	_, caller := p.me(t, browser, nil)
	bearer := p.issuer.AccessToken(authtest.Claims{"sub": "1", "email": "ada@example.com", "name": "Ada"})

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		for want, header := range map[int][]http.Header{
			http.StatusForbidden: {{}, {"X-Csrf-Token": {""}}, {"X-Csrf-Token": {"wrong"}}},
			http.StatusOK:        {{"X-Csrf-Token": {caller.CSRFToken.Reveal()}}, {"Authorization": {"Bearer " + bearer}}},
		} {
			for _, sent := range header {
				status, _, _ := p.send(t, browser, method, p.url+"/me", sent)
				assert.Equal(t, want, status, "%s with %v", method, sent)
			}
		}
	}
}

func TestAuthenticator_Authenticate_BearerTokenWins(t *testing.T) {
	p, browser := newPortal(t), newBrowser(t)
	p.send(t, browser, http.MethodGet, p.url+"/auth/login", nil)
	bob := p.issuer.AccessToken(authtest.Claims{"sub": "2", "email": "bob@example.com"})

	status, caller := p.me(t, browser, http.Header{"Authorization": {"bearer " + bob}})
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "bob@example.com", caller.Email)
	assert.Equal(t, ViaBearer, caller.Via)
	assert.True(t, caller.CSRFToken.IsEmpty())

	status, _ = p.me(t, browser, http.Header{"Authorization": {"Bearer invalid"}})
	assert.Equal(t, http.StatusUnauthorized, status, "even with a valid session")
	status, _ = p.me(t, browser, http.Header{"Authorization": {"Basic YTpi"}})
	assert.Equal(t, http.StatusOK, status, "other schemes are none of our business")

	impostor := p.issuer.AccessToken(authtest.Claims{"sub": "3", "email": "bob@example.com"})
	status, _ = p.me(t, http.DefaultClient, http.Header{"Authorization": {"Bearer " + impostor}})
	assert.Equal(t, http.StatusUnauthorized, status, "the address belongs to somebody else")

	unverified := p.issuer.AccessToken(authtest.Claims{"sub": "2", "email": "bob@example.com", "email_verified": false})
	status, _ = p.me(t, http.DefaultClient, http.Header{"Authorization": {"Bearer " + unverified}})
	assert.Equal(t, http.StatusUnauthorized, status, "also for a user who exists")
}

func TestAuthenticator_Authenticate_DatabaseProblemIsNotARefusal(t *testing.T) {
	p, browser := newPortal(t), newBrowser(t)
	p.send(t, browser, http.MethodGet, p.url+"/auth/login", nil)
	execute(t, p.store, `ALTER TABLE sessions RENAME TO gone`)

	status, _ := p.me(t, browser, nil)

	assert.Equal(t, http.StatusInternalServerError, status, "a 401 would sign everybody out")
}

// A page that is left open must not keep anybody signed in.
func TestAuthenticator_Recheck_IsNoUseOfTheSession(t *testing.T) {
	p, browser := newPortal(t), newBrowser(t)
	p.send(t, browser, http.MethodGet, p.url+"/auth/login", nil)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, p.url, nil)
	require.NoError(t, err)
	for _, cookie := range browser.Jar.Cookies(request.URL) {
		request.AddCookie(cookie)
	}
	idle := config.Default().Auth.Session.IdleTTL
	for range 3 {
		caller, err := p.authenticator.Recheck(t.Context(), request)
		require.NoError(t, err)
		assert.Equal(t, "ada@example.com", caller.Email)
		assert.Contains(t, caller.Key(), "session ")
		p.clock.Advance(idle/3 + time.Second)
	}
	_, err = p.authenticator.Recheck(t.Context(), request)
	assert.ErrorIs(t, err, ErrUnauthenticated)

	bob := p.issuer.AccessToken(authtest.Claims{"sub": "2", "email": "bob@example.com"})
	request.Header.Set("Authorization", "Bearer "+bob)
	caller, err := p.authenticator.Recheck(t.Context(), request)
	require.NoError(t, err)
	assert.Equal(t, "bob@example.com", caller.Email)
}

func TestAuthenticator_Logout_IsNotForBearerTokens(t *testing.T) {
	p := newPortal(t)
	token := p.issuer.AccessToken(authtest.Claims{"sub": "1", "email": "ada@example.com"})
	status, _, _ := p.send(t, http.DefaultClient, http.MethodPost, p.url+"/auth/logout", http.Header{"Authorization": {"Bearer " + token}})
	assert.Equal(t, http.StatusUnauthorized, status)
}

func TestAuthenticator_CleanupJob(t *testing.T) {
	job := newPortal(t).authenticator.CleanupJob()
	assert.Equal(t, "session-cleanup", job.Name)
	assert.True(t, job.Singleton)
	assert.NoError(t, job.Run(t.Context()))
}
