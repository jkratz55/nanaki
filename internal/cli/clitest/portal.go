package clitest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/api/openapi"
	"github.com/jkratz55/nanaki/internal/cli/apiclient"
)

// Token is an access token that the stand-in Portal accepts.
const Token = "token-for-tests"

const basePath = "/api/v1"

// Request is one that the Portal has received.
type Request struct {
	Query  url.Values
	Header http.Header
	Body   string
}

// Handler answers a request with a status and a content, which is encoded as JSON.
type Handler func(request Request) (status int, content any)

// Portal is a stand-in for a Portal. It knows no more than what a test tells it.
type Portal struct {
	t      *testing.T
	server *httptest.Server
	router routers.Router

	mu       sync.Mutex
	tokens   map[string]bool
	handlers map[string]Handler // by method and path, such as "GET /me"
	requests map[string][]Request
}

// NewPortal starts a Portal that stops when the test ends.
func NewPortal(t *testing.T) *Portal {
	t.Helper()
	contract, err := openapi.Document()
	require.NoError(t, err)
	contract.Servers[0].URL = basePath
	router, err := gorillamux.NewRouter(contract)
	require.NoError(t, err)
	p := &Portal{
		t: t, router: router, tokens: map[string]bool{Token: true}, handlers: map[string]Handler{}, requests: map[string][]Request{},
	}
	p.server = httptest.NewServer(p)
	t.Cleanup(p.server.Close)
	return p
}

// URL returns the address of the Portal.
func (p *Portal) URL() string {
	return p.server.URL
}

// Accept makes another access token valid, or an existing one invalid.
func (p *Portal) Accept(token string, isValid bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tokens[token] = isValid
}

// Handle says how a request is answered, such as "GET /me".
func (p *Portal) Handle(route string, handler Handler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.handlers[route] = handler
}

// Answer makes the Portal always answer a request in the same way.
func (p *Portal) Answer(route string, status int, content any) {
	p.Handle(route, func(Request) (int, any) { return status, content })
}

// Refuse makes the Portal answer a request with an error.
func (p *Portal) Refuse(route string, status int, code apiclient.ErrorCode, message string, fields ...apiclient.FieldError) {
	p.Answer(route, status, Refusal(code, message, fields...))
}

// Refusal is the content of an error.
func Refusal(code apiclient.ErrorCode, message string, fields ...apiclient.FieldError) apiclient.ErrorResponse {
	detail := apiclient.ErrorDetail{Code: code, Message: message, RequestID: "request-1"}
	if fields != nil {
		detail.Fields = &fields
	}
	return apiclient.ErrorResponse{Error: detail}
}

// Requests returns the requests of one kind, in the order in which they came.
func (p *Portal) Requests(route string) []Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests[route]
}

// Only returns the only request of one kind.
func (p *Portal) Only(route string) Request {
	p.t.Helper()
	requests := p.Requests(route)
	require.Len(p.t, requests, 1, route)
	return requests[0]
}

// ServeHTTP answers a request.
func (p *Portal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	assert.NoError(p.t, err)
	r.Body = io.NopCloser(bytes.NewReader(body))
	// Before the validation, which adds the defaults of the contract.
	request := Request{Query: r.URL.Query(), Header: r.Header.Clone(), Body: string(body)}
	route, parameters, err := p.router.FindRoute(r)
	if !assert.NoError(p.t, err, "%s %s", r.Method, r.URL) {
		http.Error(w, "no such route", http.StatusNotFound)
		return
	}
	input := &openapi3filter.RequestValidationInput{
		Request: r, PathParams: parameters, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	}
	assert.NoError(p.t, openapi3filter.ValidateRequest(r.Context(), input))

	key := r.Method + " " + strings.TrimPrefix(r.URL.Path, basePath)
	p.mu.Lock()
	handler := p.handlers[key]
	isSignedIn := p.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	p.requests[key] = append(p.requests[key], request)
	p.mu.Unlock()

	var (
		status  int
		content any
	)
	switch {
	case !isSignedIn && key != "GET /auth/config":
		status, content = http.StatusUnauthorized, Refusal(apiclient.ErrorCodeUnauthenticated, "You are not signed in.")
	case !assert.NotNil(p.t, handler, "nobody expected %s", key):
		status, content = http.StatusInternalServerError, Refusal(apiclient.ErrorCodeInternal, "Something went wrong.")
	default:
		status, content = handler(request)
	}
	p.answer(r.Context(), w, input, status, content)
}

func (p *Portal) answer(ctx context.Context, w http.ResponseWriter, input *openapi3filter.RequestValidationInput, status int, content any) {
	encoded, err := json.Marshal(content)
	assert.NoError(p.t, err)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	assert.NoError(p.t, openapi3filter.ValidateResponse(ctx, &openapi3filter.ResponseValidationInput{
		RequestValidationInput: input, Status: status, Header: w.Header(), Body: io.NopCloser(bytes.NewReader(encoded)),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}), "the answer of the test does not match the contract: %s", encoded)
	w.WriteHeader(status)
	_, _ = w.Write(encoded)
}
