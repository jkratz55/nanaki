package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest"
	"go.uber.org/zap/zaptest/observer"

	"github.com/jkratz55/nanaki/api/openapi"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/auth/authtest"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/secret"
)

// administrator is an administrator of every running Portal.
const administrator = "root@example.com"

// running is a Server that a test talks to.
type running struct {
	url      string
	issuer   *authtest.Provider
	store    *db.Store
	events   *events.Broker // hears nothing from the database
	metrics  *prometheus.Registry
	callers  *auth.Authenticator
	logs     *observer.ObservedLogs
	spans    *tracetest.SpanRecorder
	contract routers.Router
	answered map[string]bool // operations that succeeded
	stop     func()          // returns when the server has stopped
}

func start(t *testing.T) running {
	t.Helper()
	return startWith(t, func(*config.Config) {})
}

// startWith is start with other settings.
func startWith(t *testing.T, change func(*config.Config)) running {
	t.Helper()
	issuer, store, metrics := authtest.NewProvider(t), dbtest.NewStore(t), prometheus.NewPedanticRegistry()
	core, logs := observer.New(zap.DebugLevel)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.WrapCore(func(output zapcore.Core) zapcore.Core {
		return zapcore.NewTee(output, core)
	})))
	settings := config.Default()
	settings.HTTP.Address = "127.0.0.1:0"
	settings.Auth.BootstrapAdmins = []string{administrator}
	settings.Auth.Session.SecureCookie = false
	settings.Auth.OIDC.IssuerURL = issuer.IssuerURL()
	settings.Auth.OIDC.ClientSecret = secret.New(authtest.ClientSecret)
	change(&settings)
	provider, err := auth.Discover(t.Context(), settings.Auth.OIDC, "http://localhost", http.DefaultClient, clock.System{}, logger)
	require.NoError(t, err)
	authenticator := auth.NewAuthenticator(provider, store, settings.Auth, clock.System{}, logger)
	broker, spans := events.NewBroker(), tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)).Tracer("")
	server, err := NewServer(t.Context(), settings, Dependencies{
		Store: store, Events: broker, Authenticator: authenticator, Login: auth.NewLoginHandler(store, authenticator),
		Metrics: metrics, Tracer: tracer, Web: webApplication, Logger: logger,
	})
	require.NoError(t, err)
	document, err := openapi.Document()
	require.NoError(t, err)
	contract, err := gorillamux.NewRouter(document)
	require.NoError(t, err)

	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- server.Run(ctx) }()
	end := sync.OnceFunc(func() {
		stop()
		assert.NoError(t, <-stopped)
	})
	t.Cleanup(end)
	return running{
		url: "http://" + server.Address(), issuer: issuer, store: store, events: broker, metrics: metrics, callers: authenticator, logs: logs, spans: spans,
		contract: contract, answered: map[string]bool{}, stop: end,
	}
}

// Whoever opens connections and does nothing with them must not be able to keep them.
func TestNewHTTPServer_EndsConnectionsThatDoNothing(t *testing.T) {
	const limit = 200 * time.Millisecond
	mux := http.NewServeMux()
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(w, r.Body) })
	mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) { // as eventStream does it
		controller := http.NewResponseController(w)
		for range 5 {
			time.Sleep(limit)
			if r.Context().Err() != nil {
				return
			}
			_ = controller.SetWriteDeadline(time.Now().Add(limit))
			_, _ = io.WriteString(w, "event\n")
			_ = controller.Flush()
		}
	})
	server := newHTTPServer(mux, connectionLimits{header: limit, read: limit, write: 2 * limit, idle: limit}, zap.NewNop())
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	send := func(text string) (received string) {
		connection, err := net.Dial("tcp", listener.Addr().String())
		require.NoError(t, err)
		defer func() { _ = connection.Close() }()
		_, err = io.WriteString(connection, text)
		require.NoError(t, err)
		require.NoError(t, connection.SetReadDeadline(time.Now().Add(10*time.Second)))
		content, err := io.ReadAll(connection)
		require.NotErrorIs(t, err, os.ErrDeadlineExceeded, "the server never closed the connection")
		return string(content)
	}
	send("POST /echo HTTP/1.1\r\nHost: x\r\n")
	send("POST /echo HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\nabc")
	assert.Contains(t, send("POST /echo HTTP/1.1\r\nHost: x\r\nContent-Length: 3\r\n\r\nabc"), "abc", "then it is idle")
	assert.Equal(t, 5, strings.Count(send("GET /stream HTTP/1.1\r\nHost: x\r\n\r\n"), "event\n"), "a stream goes on")
}

func TestLimitTime(t *testing.T) {
	for path, isLimited := range map[string]bool{"/api/v1/instances": true, "/auth/login": true, eventsRoute: false} {
		c := echo.New().NewContext(httptest.NewRequest(http.MethodGet, path, nil), httptest.NewRecorder())
		require.NoError(t, limitTime(time.Minute)(func(c *echo.Context) error {
			_, hasDeadline := c.Request().Context().Deadline()
			assert.Equal(t, isLimited, hasDeadline, path)
			return nil
		})(c))
	}
}

// token returns an access token of the user with the address.
func (r running) token(email string) string {
	return r.issuer.AccessToken(authtest.Claims{"sub": email, "email": email, "email_verified": true, "name": email})
}

// call sends a request to the API on behalf of a user, who may be nobody, and decodes
// the answer into target. Every answer has to match the contract.
func (r running) call(t *testing.T, email, method, path string, body, target any) answer {
	t.Helper()
	return r.callWith(t, email, method, path, nil, body, target)
}

// callWith is call with additional headers.
func (r running) callWith(t *testing.T, email, method, path string, header http.Header, body, target any) answer {
	t.Helper()
	content, isText := body.(string)
	if body != nil && !isText {
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		content = string(encoded)
	}
	request, err := http.NewRequestWithContext(t.Context(), method, r.url+"/api/v1"+path, strings.NewReader(content))
	require.NoError(t, err)
	maps.Copy(request.Header, header)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if email != "" {
		request.Header.Set("Authorization", "Bearer "+r.token(email))
	}
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	received, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	route, parameters, err := r.contract.FindRoute(request)
	require.NoError(t, err)
	require.NoError(t, openapi3filter.ValidateResponse(t.Context(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: request, PathParams: parameters, Route: route},
		Status:                 response.StatusCode, Header: response.Header, Body: io.NopCloser(bytes.NewReader(received)),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}), "%s %s: %d %s", method, path, response.StatusCode, received)
	if response.StatusCode < http.StatusMultipleChoices {
		r.answered[route.Operation.OperationID] = true
	}
	if target != nil {
		require.NoError(t, json.Unmarshal(received, target), string(received))
	}
	return answer{response.StatusCode, response.Header}
}

// refused is call for a request that must fail. It returns the error.
func (r running) refused(t *testing.T, email, method, path string, body any, status int) apigen.ErrorDetail {
	t.Helper()
	var refusal apigen.ErrorResponse
	require.Equal(t, status, r.call(t, email, method, path, body, &refusal).status, "%s %s: %+v", method, path, refusal)
	return refusal.Error
}

// create is call for a request that creates something. It returns the ID.
func (r running) create(t *testing.T, path string, body any) string {
	t.Helper()
	var created struct {
		ID string `json:"id"`
	}
	var received json.RawMessage
	response := r.call(t, administrator, http.MethodPost, path, body, &received)
	require.Equal(t, http.StatusCreated, response.status, "%s: %s", path, received)
	require.NoError(t, json.Unmarshal(received, &created))
	return created.ID
}

// userID returns the ID of a user, who thereby exists.
func (r running) userID(t *testing.T, email string) string {
	t.Helper()
	var me apigen.Me
	require.Equal(t, http.StatusOK, r.call(t, email, http.MethodGet, "/me", nil, &me).status)
	return me.User.ID.String()
}

// outcomes returns how the changes of one kind went, according to the audit log.
func (r running) outcomes(t *testing.T, action string) []string {
	t.Helper()
	return r.query(t, `SELECT outcome FROM audit_log WHERE action = $1 ORDER BY id`, action)
}

// query returns the text that a statement selects.
func (r running) query(t *testing.T, statement string, arguments ...any) []string {
	t.Helper()
	connection, err := r.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	rows, err := connection.Query(t.Context(), statement, arguments...)
	require.NoError(t, err)
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return found
}

// execute changes what no request can, such as what an Agent reports.
func (r running) execute(t *testing.T, statement string) {
	t.Helper()
	connection, err := r.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	_, err = connection.Exec(t.Context(), statement)
	require.NoError(t, err)
}

// record stores what an Agent reports about an instance in namespace redis.
func (r running) record(t *testing.T, clusterID string, message *agentpb.Instance) {
	t.Helper()
	message.Ref.Namespace = "redis"
	require.NoError(t, r.store.WithTx(t.Context(), func(tx *db.Tx) error {
		return instances.NewRecorder(clusterID, zaptest.NewLogger(t)).Update(t.Context(), tx, message)
	}))
}

// instance returns the only instance with the name, for an administrator.
func (r running) instance(t *testing.T, name string) apigen.InstanceDetail {
	t.Helper()
	var list apigen.InstanceList
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/instances?name="+name, nil, &list).status)
	require.Len(t, list.Items, 1)
	var detail apigen.InstanceDetail
	path := "/instances/" + list.Items[0].ID.String()
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, path, nil, &detail).status)
	return detail
}

// provision requests an instance.
func (r running) provision(t *testing.T, email string, body object) apigen.InstanceChange {
	t.Helper()
	var change apigen.InstanceChange
	var received json.RawMessage
	require.Equal(t, http.StatusAccepted, r.call(t, email, http.MethodPost, "/instances", body, &received).status, string(received))
	require.NoError(t, json.Unmarshal(received, &change))
	require.NotNil(t, change.ChangeRequest)
	return change
}

// follow opens an event stream. Without an address, the client identifies itself.
func (r running) follow(t *testing.T, client *http.Client, url, email string) streamed {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	require.NoError(t, err)
	if email != "" {
		request.Header.Set("Authorization", "Bearer "+r.token(email))
	}
	response, err := client.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	require.Equal(t, http.StatusOK, response.StatusCode)
	messages := make(chan string, 1000)
	go func() {
		defer close(messages)
		lines, message := bufio.NewScanner(response.Body), []string{}
		for lines.Scan() {
			if lines.Text() != "" {
				message = append(message, lines.Text())
				continue
			}
			messages <- strings.Join(message, " ")
			message = nil
		}
	}()
	require.Equal(t, ": connected", <-messages)
	return streamed{messages, response.Header}
}

// quick returns the address of event streams that look every few milliseconds whether
// their callers still have access.
func (r running) quick(t *testing.T) (*eventsHandler, string) {
	t.Helper()
	handler := newEventsHandler(Dependencies{
		Events: r.events, Authenticator: r.callers, Metrics: prometheus.NewRegistry(), Logger: zaptest.NewLogger(t),
	}, make(chan struct{}))
	handler.keepalive = 20 * time.Millisecond
	router := echo.New()
	router.GET("/", handler.stream, r.callers.Middleware)
	server := httptest.NewServer(router)
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
	})
	return handler, server.URL
}

// listen passes on what is published in the database. It returns when that works.
func (r running) listen(t *testing.T) {
	t.Helper()
	listener := events.NewListener(r.store.Connect, r.events, zaptest.NewLogger(t))
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		listener.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-stopped
	})
	require.Eventually(t, listener.Connected, 10*time.Second, 10*time.Millisecond)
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

// signIn returns a browser in which ada@example.com has signed in, and what the Portal
// says about her.
func (r running) signIn(t *testing.T) (*http.Client, apigen.Me) {
	t.Helper()
	r.issuer.SetUser(authtest.Claims{"sub": "ada@example.com", "email": "ada@example.com", "email_verified": true})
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
	r.get(t, browser, callback.RequestURI(), nil, nil) // Ends at "/", the web application.

	var me apigen.Me
	require.Equal(t, http.StatusOK, r.get(t, browser, "/api/v1/me", nil, &me).status)
	return browser, me
}

func TestServer_Me_AfterBrowserLogin(t *testing.T) {
	_, me := start(t).signIn(t)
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
		"/auth/nothing":   {http.StatusNotFound, apigen.ErrorCodeNotFound},
		"/api/v1/change-requests/" + id + "/approve": {http.StatusMethodNotAllowed, apigen.ErrorCodeBadRequest},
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
		Authenticator: &auth.Authenticator{}, Login: &auth.LoginHandler{}, Metrics: prometheus.NewRegistry(),
		Tracer: noop.NewTracerProvider().Tracer(""), Logger: zaptest.NewLogger(t),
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
