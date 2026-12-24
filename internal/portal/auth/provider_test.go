package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/auth/authtest"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/secret"
)

func newOIDCConfig(issuerURL string) config.OIDCConfig {
	settings := config.Default().Auth.OIDC
	settings.IssuerURL, settings.ClientSecret = issuerURL, secret.New(authtest.ClientSecret)
	return settings
}

func discover(t *testing.T, issuer *authtest.Provider, publicURL string) *Provider {
	t.Helper()
	provider, err := Discover(
		t.Context(), newOIDCConfig(issuer.IssuerURL()), publicURL, http.DefaultClient, clock.System{}, zaptest.NewLogger(t))
	require.NoError(t, err)
	return provider
}

func TestDiscover_RefusesProvidersThatCannotWork(t *testing.T) {
	var document string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(document))
	}))
	defer server.Close()
	for want, content := range map[string]string{
		"auth.oidc.issuerUrl":  `{"issuer": "https://another.example"}`,
		"end_session_endpoint": `{"issuer": "` + server.URL + `", "authorization_endpoint": "x", "token_endpoint": "x"}`,
	} {
		document = content
		started := time.Now()
		_, err := Discover(t.Context(), newOIDCConfig(server.URL), "", http.DefaultClient, clock.System{}, zaptest.NewLogger(t))
		require.ErrorContains(t, err, want)
		assert.Less(t, time.Since(started), discoveryPause, "trying again would not help")
	}
}

// unreachable fails every request.
type unreachable struct{ attempts int }

func (u *unreachable) RoundTrip(*http.Request) (*http.Response, error) {
	u.attempts++
	return nil, http.ErrServerClosed
}

func TestDiscover_KeepsTryingForAWhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		transport := &unreachable{}
		started := time.Now()
		_, err := Discover(t.Context(), newOIDCConfig("https://id.example.com"), "",
			&http.Client{Transport: transport}, clock.System{}, zaptest.NewLogger(t))

		require.ErrorIs(t, err, http.ErrServerClosed)
		assert.Equal(t, discoveryPatience, time.Since(started))
		assert.Greater(t, transport.attempts, 20)
	})
}

func TestProvider_VerifyBearer(t *testing.T) {
	issuer, stranger := authtest.NewProvider(t), authtest.NewProvider(t)
	provider := discover(t, issuer, "")
	with := func(name string, value any) authtest.Claims {
		claims := authtest.Claims{"sub": "1", "email": "ada@example.com"}
		if name != "" {
			claims[name] = value
		}
		return claims
	}

	claims, err := provider.verifyBearer(t.Context(), issuer.AccessToken(with("", nil)))
	require.NoError(t, err)
	assert.Equal(t, "1", claims.Subject)
	assert.Equal(t, "ada@example.com", claims.Email)
	assert.True(t, claims.EmailVerified)
	claims, err = provider.verifyBearer(t.Context(), issuer.AccessToken(with("email_verified", nil)))
	require.NoError(t, err)
	assert.False(t, claims.EmailVerified, "whoever says nothing does not vouch for it")
	_, err = provider.verifyBearer(t.Context(), issuer.AccessToken(with("aud", []string{"account", authtest.ClientID})))
	require.NoError(t, err)

	for name, token := range map[string]string{
		"for somebody else":      issuer.AccessToken(with("aud", "another-client")),
		"expired":                issuer.AccessToken(with("exp", time.Now().Add(-time.Minute).Unix())),
		"without subject":        issuer.AccessToken(with("sub", "")),
		"without e-mail address": issuer.AccessToken(with("email", "")),
		"ID token of the Portal": issuer.AccessToken(with("azp", authtest.ClientID)),
		"ID token of the CLI":    issuer.AccessToken(with("typ", "ID")),
		"of another issuer":      stranger.AccessToken(with("", nil)),
		"with a forged issuer":   stranger.AccessToken(with("iss", issuer.IssuerURL())),
		"no token":               "",
	} {
		_, err := provider.verifyBearer(t.Context(), token)
		assert.Error(t, err, name)
	}
}

func TestProvider_SignOutURL(t *testing.T) {
	issuer := authtest.NewProvider(t)
	provider := discover(t, issuer, "https://nanaki.example.com")

	for hint, want := range map[string]url.Values{
		"token": {"id_token_hint": {"token"}},
		"":      {"client_id": {authtest.ClientID}},
	} {
		address, err := url.Parse(provider.signOutURL(hint))
		require.NoError(t, err)
		assert.Equal(t, "/logout", address.Path)
		want.Set("post_logout_redirect_uri", "https://nanaki.example.com/signed-out")
		assert.Equal(t, want, address.Query())
	}
}
