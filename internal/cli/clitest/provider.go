package clitest

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

// ClientID is how the CLI is known to the stand-in for an identity provider.
const ClientID = "nanaki-cli"

// Provider is a stand-in for an identity provider that supports the OAuth device flow. Every
// refresh token can be used once.
type Provider struct {
	server *httptest.Server
	portal *Portal

	mu sync.Mutex
	// Decision is what the user does with the code: "" to agree, or the error code of the
	// standard, such as access_denied.
	decision string
	lifetime int // of access tokens, in seconds
	refresh  string
	revoked  []string
	issued   int
}

// NewProvider starts a provider whose access tokens the Portal accepts, and tells the Portal
// to send people there.
func NewProvider(t *testing.T, portal *Portal) *Provider {
	t.Helper()
	p := &Provider{portal: portal, lifetime: 300}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.serveDiscovery)
	mux.HandleFunc("POST /device", p.serveDevice)
	mux.HandleFunc("POST /token", p.serveToken)
	mux.HandleFunc("POST /revoke", p.serveRevocation)
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	portal.Answer("GET /auth/config", http.StatusOK, map[string]any{
		"issuerUrl": p.server.URL, "cliClientId": ClientID, "scopes": []string{"openid", "email"}, "audience": "nanaki-portal",
	})
	return p
}

// Decide says what the user does at the provider: nothing special if the code is empty, or
// what the standard calls access_denied or expired_token.
func (p *Provider) Decide(code string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.decision = code
}

// SetLifetime says for how many seconds the next access tokens are valid.
func (p *Provider) SetLifetime(seconds int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lifetime = seconds
}

// EndSession makes the refresh token invalid.
func (p *Provider) EndSession() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refresh = ""
}

// Issued returns how many access tokens there have been.
func (p *Provider) Issued() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.issued
}

// Revoked returns the refresh tokens that were given back.
func (p *Provider) Revoked() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.revoked)
}

func (p *Provider) serveDiscovery(w http.ResponseWriter, _ *http.Request) {
	url := p.server.URL
	respond(w, http.StatusOK, map[string]any{
		"issuer": url, "authorization_endpoint": url + "/auth", "token_endpoint": url + "/token", "jwks_uri": url + "/keys",
		"device_authorization_endpoint": url + "/device", "revocation_endpoint": url + "/revoke",
	})
}

func (p *Provider) serveDevice(w http.ResponseWriter, r *http.Request) {
	if r.PostFormValue("client_id") != ClientID || r.PostFormValue("scope") != "openid email" {
		respond(w, http.StatusBadRequest, map[string]any{"error": "invalid_client"})
		return
	}
	respond(w, http.StatusOK, map[string]any{
		"device_code": "device-1", "user_code": "ABCD-EFGH", "verification_uri": p.server.URL + "/activate",
		"verification_uri_complete": p.server.URL + "/activate?code=ABCD-EFGH", "expires_in": 60, "interval": 1,
	})
}

func (p *Provider) serveToken(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	refuse := func(code string) { respond(w, http.StatusBadRequest, map[string]any{"error": code}) }
	switch grant := r.PostFormValue("grant_type"); {
	case r.PostFormValue("client_id") != ClientID:
		refuse("invalid_client")
		return
	case grant == "urn:ietf:params:oauth:grant-type:device_code" && r.PostFormValue("device_code") == "device-1":
		if p.decision != "" {
			refuse(p.decision)
			return
		}
	case grant == "refresh_token" && p.refresh != "" && r.PostFormValue("refresh_token") == p.refresh:
	default:
		refuse("invalid_grant")
		return
	}
	access := "access-" + rand.Text()
	p.portal.Accept(access, true)
	p.refresh = "refresh-" + rand.Text()
	p.issued++
	respond(w, http.StatusOK, map[string]any{
		"access_token": access, "refresh_token": p.refresh, "token_type": "Bearer", "expires_in": p.lifetime,
	})
}

func (p *Provider) serveRevocation(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.revoked = append(p.revoked, r.PostFormValue("token"))
	w.WriteHeader(http.StatusOK)
}

func respond(w http.ResponseWriter, status int, content any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(content)
}
