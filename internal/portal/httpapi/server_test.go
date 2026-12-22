package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/auth/authtest"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/secret"
)

// running is a Server that a test talks to.
type running struct {
	url    string
	issuer *authtest.Provider
	store  *db.Store
}

func start(t *testing.T) running {
	t.Helper()
	issuer, store, logger := authtest.NewProvider(t), dbtest.NewStore(t), zaptest.NewLogger(t)
	settings := config.Default()
	settings.HTTP.Address = "127.0.0.1:0"
	settings.Auth.Session.SecureCookie = false
	settings.Auth.OIDC.IssuerURL = issuer.IssuerURL()
	settings.Auth.OIDC.ClientSecret = secret.New(authtest.ClientSecret)
	provider, err := auth.Discover(t.Context(), settings.Auth.OIDC, "http://localhost", http.DefaultClient, clock.System{}, logger)
	require.NoError(t, err)
	authenticator := auth.NewAuthenticator(provider, store, settings.Auth, clock.System{}, logger)
	server, err := NewServer(t.Context(), settings, Dependencies{
		Store: store, Authenticator: authenticator, Login: auth.NewLoginHandler(store, authenticator), Logger: logger,
	})
	require.NoError(t, err)

	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- server.Run(ctx) }()
	t.Cleanup(func() {
		stop()
		assert.NoError(t, <-stopped)
	})
	return running{url: "http://" + server.Address(), issuer: issuer, store: store}
}

// answer is a response whose body has been read.
type answer struct {
	status int
	header http.Header
}

// get decodes the body of the response into target.
func (r running) get(t *testing.T, client *http.Client, path string, header http.Header, target any) answer {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.url+path, nil)
	require.NoError(t, err)
	if header != nil {
		request.Header = header
	}
	response, err := client.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	if target != nil {
		require.NoError(t, json.Unmarshal(body, target), string(body))
	}
	return answer{response.StatusCode, response.Header}
}

func TestServer_AuthConfigNeedsNoCaller(t *testing.T) {
	r := start(t)
	var body apigen.AuthConfig
	response := r.get(t, http.DefaultClient, "/api/v1/auth/config", nil, &body)
	assert.Equal(t, http.StatusOK, response.status)
	assert.Equal(t, apigen.AuthConfig{
		IssuerURL: r.issuer.IssuerURL(), CliClientID: "nanaki-cli", Audience: "nanaki-portal",
		Scopes: []string{"openid", "profile", "email"},
	}, body)
}

func TestServer_Me(t *testing.T) {
	r := start(t)
	token := r.issuer.AccessToken(authtest.Claims{"sub": "1", "email": "ada@example.com", "name": "Ada"})
	header := http.Header{"Authorization": {"Bearer " + token}}
	var me apigen.Me
	require.Equal(t, http.StatusOK, r.get(t, http.DefaultClient, "/api/v1/me", header, &me).status)
	assert.Equal(t, "ada@example.com", me.User.Email)
	assert.Nil(t, me.CsrfToken)
	assert.NotNil(t, me.Teams, "an empty list, not null")

	connection, err := r.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	team := uuid.New()
	_, err = connection.Exec(t.Context(), `INSERT INTO teams (id, slug, name) VALUES ($1, 'payments', 'Payments')`, team)
	require.NoError(t, err)
	_, err = connection.Exec(t.Context(), `INSERT INTO team_members (team_id, user_id, role) VALUES ($1, $2, 'owner')`, team, me.User.ID)
	require.NoError(t, err)
	r.get(t, http.DefaultClient, "/api/v1/me", header, &me)
	require.Len(t, me.Teams, 1)
	assert.Equal(t, team, me.Teams[0].ID)
	assert.Equal(t, "payments", me.Teams[0].Slug)
	assert.Equal(t, "Payments", me.Teams[0].Name)
	assert.Equal(t, apigen.TeamRole("owner"), me.Teams[0].Role)
}

func TestServer_Me_AfterBrowserLogin(t *testing.T) {
	r := start(t)
	r.issuer.SetUser(authtest.Claims{"sub": "1", "email": "ada@example.com"})
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	// The public URL of this Portal is not where it listens, as behind a gateway.
	browser := &http.Client{Jar: jar, CheckRedirect: func(request *http.Request, _ []*http.Request) error {
		if request.URL.Host == "localhost" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	callback, err := url.Parse(r.get(t, browser, "/auth/login", nil, nil).header.Get("Location"))
	require.NoError(t, err)
	r.get(t, browser, callback.RequestURI(), nil, nil) // Ends at "/", where the web application will be.

	var me apigen.Me
	require.Equal(t, http.StatusOK, r.get(t, browser, "/api/v1/me", nil, &me).status)
	assert.Equal(t, "ada@example.com", me.User.Email)
	require.NotNil(t, me.CsrfToken)
	assert.NotEmpty(t, *me.CsrfToken)
}

func TestServer_ErrorsHaveTheEnvelope(t *testing.T) {
	r := start(t)
	id := uuid.NewString()
	for path, want := range map[string]struct {
		status int
		code   apigen.ErrorCode
	}{
		"/api/v1/me":      {http.StatusUnauthorized, apigen.ErrorCodeUnauthenticated},
		"/api/v1/nothing": {http.StatusNotFound, apigen.ErrorCodeNotFound},
		"/auth/logout":    {http.StatusMethodNotAllowed, apigen.ErrorCodeBadRequest},
	} {
		var body apigen.ErrorResponse
		response := r.get(t, http.DefaultClient, path, http.Header{"X-Request-Id": {id}}, &body)
		assert.Equal(t, want.status, response.status, path)
		assert.Equal(t, want.code, body.Error.Code, path)
		assert.Equal(t, id, body.Error.RequestID, path)
		assert.Equal(t, id, response.header.Get("X-Request-Id"), path)
	}
	var body apigen.ErrorResponse
	r.get(t, http.DefaultClient, "/api/v1/me", http.Header{"X-Request-Id": {"forged"}}, &body)
	assert.NoError(t, uuid.Validate(body.Error.RequestID))
}

func TestServer_Run_FinishesRequestsInProgress(t *testing.T) {
	settings := config.Default()
	settings.HTTP.Address = "127.0.0.1:0"
	server, err := NewServer(t.Context(), settings, Dependencies{
		Authenticator: &auth.Authenticator{}, Login: &auth.LoginHandler{}, Logger: zaptest.NewLogger(t),
	})
	require.NoError(t, err)
	arrived, finish := make(chan struct{}), make(chan struct{})
	server.echo.GET("/slow", func(c *echo.Context) error {
		close(arrived)
		<-finish
		return c.NoContent(http.StatusOK)
	})
	ctx, stop := context.WithCancel(t.Context())
	stopped, answered := make(chan error, 1), make(chan int, 1)
	go func() { stopped <- server.Run(ctx) }()
	go func() {
		request, _ := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodGet, "http://"+server.Address()+"/slow", nil)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			answered <- 0
			return
		}
		defer func() { _ = response.Body.Close() }()
		answered <- response.StatusCode
	}()
	<-arrived
	stop()
	select {
	case err := <-stopped:
		t.Error("did not wait", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(finish)
	assert.Equal(t, http.StatusOK, <-answered)
	assert.NoError(t, <-stopped)
}

func TestNewIPExtractor(t *testing.T) {
	for _, test := range []struct {
		trusted         []string
		forwarded, want string
	}{
		{nil, "203.0.113.7", "10.0.0.1"},
		{[]string{"10.0.0.0/24"}, "203.0.113.7", "203.0.113.7"},
		{[]string{"10.0.0.0/24"}, "198.51.100.1, 203.0.113.7", "203.0.113.7"}, // The first was made up by the client.
		{[]string{"10.0.1.0/24"}, "203.0.113.7", "10.0.0.1"},                  // Another pod, not the gateway.
	} {
		extract, err := newIPExtractor(test.trusted)
		require.NoError(t, err)
		request := &http.Request{RemoteAddr: "10.0.0.1:1234", Header: http.Header{"X-Forwarded-For": {test.forwarded}}}
		assert.Equal(t, test.want, extract(request), "%v", test)
	}
	_, err := newIPExtractor([]string{"nonsense"})
	assert.Error(t, err)
}
