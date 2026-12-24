package authtest

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

// What the Portal must be configured with.
const (
	ClientID     = "nanaki-portal"
	ClientSecret = "for-tests"
	// CLIClientID is the client that access tokens are issued to.
	CLIClientID = "nanaki-cli"
)

const keyID = "key"

// Claims is the content of a token.
type Claims map[string]any

// Provider is an identity provider at which the same user is always signed in, so that
// it never asks anything.
type Provider struct {
	t      *testing.T
	server *httptest.Server
	keys   *oidctest.Server
	key    *rsa.PrivateKey

	mu     sync.Mutex
	user   Claims
	grants map[string]grant // by code
}

// grant is what a code can be redeemed for.
type grant struct {
	user        Claims
	nonce       string
	challenge   string
	redirectURI string
}

// NewProvider starts a Provider that stops when the test ends.
func NewProvider(t *testing.T) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	p := &Provider{
		t: t, key: key, grants: map[string]grant{},
		keys: &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: keyID, Algorithm: oidc.RS256}}},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.serveDiscovery)
	mux.HandleFunc("GET /auth", p.serveAuthorization)
	mux.HandleFunc("POST /token", p.serveToken)
	mux.Handle("GET /keys", p.keys)
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	return p
}

// IssuerURL returns the provider's address.
func (p *Provider) IssuerURL() string {
	return p.server.URL
}

// SetUser says who is signed in from now on. The claims are sub, email and so on.
func (p *Provider) SetUser(user Claims) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.user = user
}

// AccessToken returns a token for calling the Portal, as the CLI gets it. Claims in
// user replace the usual ones.
func (p *Provider) AccessToken(user Claims) string {
	return p.sign(Claims{"aud": ClientID, "azp": CLIClientID, "typ": "Bearer"}, user)
}

func (p *Provider) sign(claims ...Claims) string {
	now := time.Now()
	all := Claims{"iss": p.IssuerURL(), "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "email_verified": true}
	for _, some := range claims {
		maps.Copy(all, some)
	}
	content, err := json.Marshal(all)
	require.NoError(p.t, err)
	return oidctest.SignIDToken(p.key, keyID, oidc.RS256, string(content))
}

func (p *Provider) serveDiscovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{
		"issuer": p.IssuerURL(), "authorization_endpoint": p.IssuerURL() + "/auth", "token_endpoint": p.IssuerURL() + "/token",
		"jwks_uri": p.IssuerURL() + "/keys", "end_session_endpoint": p.IssuerURL() + "/logout",
		"id_token_signing_alg_values_supported": []string{oidc.RS256},
	})
}

func (p *Provider) serveAuthorization(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if query.Get("response_type") != "code" || query.Get("client_id") != ClientID || query.Get("code_challenge_method") != "S256" ||
		query.Get("code_challenge") == "" || query.Get("state") == "" {
		http.Error(w, "bad authorization request", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	code := rand.Text()
	p.grants[code] = grant{
		user: p.user, nonce: query.Get("nonce"), challenge: query.Get("code_challenge"), redirectURI: query.Get("redirect_uri"),
	}
	answer := url.Values{"code": {code}, "state": {query.Get("state")}}
	http.Redirect(w, r, query.Get("redirect_uri")+"?"+answer.Encode(), http.StatusFound) //nolint:gosec // Only tests get here.
}

func (p *Provider) serveToken(w http.ResponseWriter, r *http.Request) {
	id, password, _ := r.BasicAuth()
	code := r.PostFormValue("code")
	p.mu.Lock()
	granted, found := p.grants[code]
	delete(p.grants, code)
	p.mu.Unlock()
	if !found || id != ClientID || password != ClientSecret || r.PostFormValue("redirect_uri") != granted.redirectURI ||
		oauth2.S256ChallengeFromVerifier(r.PostFormValue("code_verifier")) != granted.challenge {
		http.Error(w, `{"error": "invalid_grant"}`, http.StatusBadRequest)
		return
	}
	idToken := p.sign(Claims{"aud": ClientID, "azp": ClientID, "typ": "ID", "nonce": granted.nonce}, granted.user)
	writeJSON(w, map[string]any{"access_token": "unused", "token_type": "Bearer", "id_token": idToken})
}

func writeJSON(w http.ResponseWriter, content any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(content)
}
