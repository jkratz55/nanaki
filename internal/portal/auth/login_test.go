package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/auth/authtest"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

// portal is a server with the login and one route that needs a caller.
type portal struct {
	url           string
	issuer        *authtest.Provider
	store         *db.Store
	clock         *clock.Fake
	authenticator *Authenticator
}

func newPortal(t *testing.T) *portal {
	t.Helper()
	router := echo.New()
	router.HTTPErrorHandler = func(c *echo.Context, err error) {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, ErrUnauthenticated):
			status = http.StatusUnauthorized
		case errors.Is(err, ErrCSRF):
			status = http.StatusForbidden
		}
		_ = c.String(status, err.Error())
	}
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	p := &portal{url: server.URL, issuer: authtest.NewProvider(t), store: dbtest.NewStore(t), clock: clock.NewFake(today)}
	p.issuer.SetUser(authtest.Claims{"sub": "1", "email": "ada@example.com", "name": "Ada"})
	settings := config.Default().Auth
	settings.Session.SecureCookie = false // The test server speaks plain HTTP.
	p.authenticator = NewAuthenticator(discover(t, p.issuer, p.url), p.store, settings, p.clock, zaptest.NewLogger(t))
	NewLoginHandler(p.store, p.authenticator).Register(router.Group("/auth"), p.authenticator.Middleware)
	router.Any("/me", func(c *echo.Context) error {
		caller, _ := CallerFrom(c.Request().Context())
		return c.JSON(http.StatusOK, answeredCaller{Identity: caller.Identity, CSRFToken: caller.CSRFToken.Reveal()})
	}, p.authenticator.Middleware)
	return p
}

// answeredCaller is a Caller on its way to the test. A Caller itself hides the token.
type answeredCaller struct {
	Identity
	CSRFToken string
}

// newBrowser returns a client that keeps cookies. It follows redirects as far as the
// Portal's own pages, which do not exist here.
func newBrowser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	return &http.Client{Jar: jar}
}

// send returns the status, the body and the address where the redirects ended.
func (p *portal) send(t *testing.T, browser *http.Client, method, address string, header http.Header) (int, string, *url.URL) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, address, nil)
	require.NoError(t, err)
	if header != nil {
		request.Header = header
	}
	response, err := browser.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(body), response.Request.URL
}

// me returns the caller as the Portal sees them.
func (p *portal) me(t *testing.T, browser *http.Client, header http.Header) (int, Caller) {
	t.Helper()
	status, body, _ := p.send(t, browser, http.MethodGet, p.url+"/me", header)
	var answered answeredCaller
	if status == http.StatusOK {
		require.NoError(t, json.Unmarshal([]byte(body), &answered))
	}
	return status, Caller{Identity: answered.Identity, CSRFToken: secret.New(answered.CSRFToken)}
}

// startLogin returns the callback address with which the provider answers, without
// going there.
func (p *portal) startLogin(t *testing.T, browser *http.Client) (callback string) {
	t.Helper()
	careful := *browser
	careful.CheckRedirect = func(request *http.Request, _ []*http.Request) error {
		if request.URL.Path == callbackPath {
			callback = request.URL.String()
			return http.ErrUseLastResponse
		}
		return nil
	}
	p.send(t, &careful, http.MethodGet, p.url+"/auth/login?returnTo=/instances", nil)
	require.NotEmpty(t, callback)
	return callback
}

func (p *portal) auditOutcomes(t *testing.T) (outcomes []string) {
	t.Helper()
	connection, err := p.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	require.NoError(t, connection.QueryRow(t.Context(),
		`SELECT coalesce(array_agg(outcome::text ORDER BY at), '{}') FROM audit_log WHERE action = 'login'`).Scan(&outcomes))
	return outcomes
}

func TestLoginHandler_SignsInAndOut(t *testing.T) {
	p, browser := newPortal(t), newBrowser(t)
	status, _ := p.me(t, browser, nil)
	assert.Equal(t, http.StatusUnauthorized, status)

	_, _, end := p.send(t, browser, http.MethodGet, p.url+"/auth/login?returnTo="+url.QueryEscape("/instances?page=2"), nil)
	assert.Equal(t, p.url+"/instances?page=2", end.String())
	status, caller := p.me(t, browser, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "ada@example.com", caller.Email)
	assert.Equal(t, ViaSession, caller.Via)
	assert.Equal(t, []string{"success"}, p.auditOutcomes(t))

	address, err := url.Parse(p.url)
	require.NoError(t, err)
	stolen := http.Header{"Cookie": {browser.Jar.Cookies(address)[0].String()}}
	status, _, _ = p.send(t, browser, http.MethodPost, p.url+"/auth/logout", nil)
	assert.Equal(t, http.StatusForbidden, status, "without the CSRF token")
	status, body, _ := p.send(t, browser, http.MethodPost, p.url+"/auth/logout", http.Header{"X-Csrf-Token": {caller.CSRFToken.Reveal()}})
	require.Equal(t, http.StatusOK, status)
	var answer struct{ LogoutURL string }
	require.NoError(t, json.Unmarshal([]byte(body), &answer))
	assert.Contains(t, answer.LogoutURL, p.issuer.IssuerURL()+"/logout?id_token_hint=ey")

	assert.Empty(t, browser.Jar.Cookies(address))
	status, _ = p.me(t, http.DefaultClient, stolen)
	assert.Equal(t, http.StatusUnauthorized, status, "the session itself has ended")
}

func TestLoginHandler_Callback_OnlyInTheBrowserThatStarted(t *testing.T) {
	p, attacker, victim := newPortal(t), newBrowser(t), newBrowser(t)
	callback := p.startLogin(t, attacker)

	status, body, _ := p.send(t, victim, http.MethodGet, callback, nil)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, body, "not started in this browser")
	status, _ = p.me(t, victim, nil)
	assert.Equal(t, http.StatusUnauthorized, status)

	_, _, end := p.send(t, attacker, http.MethodGet, callback, nil)
	assert.Equal(t, "/instances", end.Path)
	status, _, _ = p.send(t, attacker, http.MethodGet, callback, nil)
	assert.Equal(t, http.StatusBadRequest, status, "a second time")
}

func TestLoginHandler_Callback_StartsAgainIfItTookTooLong(t *testing.T) {
	p, browser := newPortal(t), newBrowser(t)
	callback := p.startLogin(t, browser)
	p.clock.Advance(loginTTL)

	var visited []string
	browser.CheckRedirect = func(request *http.Request, _ []*http.Request) error {
		visited = append(visited, request.URL.Path)
		return nil
	}
	_, _, end := p.send(t, browser, http.MethodGet, callback, nil)

	assert.Equal(t, "/instances", end.Path)
	assert.Equal(t, []string{"/auth/login", "/auth", "/auth/callback", "/instances"}, visited)
	status, _ := p.me(t, browser, nil)
	assert.Equal(t, http.StatusOK, status)
}

func TestLoginHandler_Callback_ExplainsWhatWentWrong(t *testing.T) {
	p := newPortal(t)
	with := func(name, value string) string {
		browser := newBrowser(t)
		address, err := url.Parse(p.startLogin(t, browser))
		require.NoError(t, err)
		query := address.Query()
		query.Set(name, value)
		address.RawQuery = query.Encode()
		_, body, _ := p.send(t, browser, http.MethodGet, address.String(), nil)
		status, _ := p.me(t, browser, nil)
		assert.Equal(t, http.StatusUnauthorized, status)
		return body
	}
	refused := with("error", "<script>access_denied")
	assert.Contains(t, refused, "did not let you sign in")
	assert.NotContains(t, refused, "access_denied")
	assert.Contains(t, with("code", "forged"), "could not confirm who you are")

	p.issuer.SetUser(authtest.Claims{"sub": "2", "email": "ada@example.com", "email_verified": false})
	assert.Contains(t, with("unrelated", ""), "Your e-mail address is not verified")
	p.issuer.SetUser(authtest.Claims{"sub": "1", "email": "ada@example.com"})

	execute(t, p.store, `INSERT INTO users (id, subject, email, display_name)
		VALUES (gen_random_uuid(), 'another', 'ada@example.com', '')`)
	assert.Contains(t, with("unrelated", ""), "Another account already uses")
	assert.Equal(t, []string{"denied", "denied"}, p.auditOutcomes(t))
}

// The ID token of one login must not finish another.
func TestLoginHandler_Callback_ChecksTheNonce(t *testing.T) {
	p, browser := newPortal(t), newBrowser(t)
	callback := p.startLogin(t, browser)
	execute(t, p.store, `UPDATE login_states SET nonce = 'of another login'`)

	status, _, _ := p.send(t, browser, http.MethodGet, callback, nil)

	assert.Equal(t, http.StatusBadGateway, status)
}

func TestLoginHandler_Login_TwoTabs(t *testing.T) {
	p, browser := newPortal(t), newBrowser(t)
	first, second := p.startLogin(t, browser), p.startLogin(t, browser)
	for _, callback := range []string{first, second} {
		_, _, end := p.send(t, browser, http.MethodGet, callback, nil)
		assert.Equal(t, "/instances", end.Path)
	}
}

func TestLoginAttempt_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, loginAttempt{verifier: secret.New("hunter2")}, "hunter2")
}
