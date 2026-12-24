package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"go.uber.org/zap"
	"golang.org/x/oauth2"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/config"
)

const (
	callbackPath  = "/auth/callback"
	signedOutPath = "/signed-out" // a page of the web application

	// How long Discover waits for a provider that does not answer.
	discoveryPatience = time.Minute
	discoveryPause    = 2 * time.Second
)

// Provider is the OpenID Connect identity provider.
type Provider struct {
	client       *http.Client
	oauth        oauth2.Config
	idTokens     *oidc.IDTokenVerifier
	accessTokens *oidc.IDTokenVerifier
	endSession   *url.URL
	afterSignOut string
	clientID     string // the Portal's own
}

// Discover reads the provider's configuration. If the provider does not answer, it
// keeps trying for a while: after an outage everything starts at the same time.
func Discover(
	ctx context.Context, settings config.OIDCConfig, publicURL string, client *http.Client, now clock.Clock, logger *zap.Logger,
) (*Provider, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryPatience)
	defer cancel()
	for {
		// The provider keeps the client, but not the context, for fetching keys later.
		found, err := oidc.NewProvider(oidc.ClientContext(ctx, client), settings.IssuerURL)
		if err == nil {
			return newProvider(found, settings, publicURL, client, now)
		}
		var mismatch *oidc.IssuerMismatchError
		if errors.As(err, &mismatch) {
			return nil, fmt.Errorf("auth.oidc.issuerUrl: %w", err)
		}
		logger.Warn("identity provider not available", zap.Error(err), zap.Duration("retry_in_seconds", discoveryPause))
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("identity provider not available: %w", err)
		case <-time.After(discoveryPause):
		}
	}
}

func newProvider(
	found *oidc.Provider, settings config.OIDCConfig, publicURL string, client *http.Client, now clock.Clock,
) (*Provider, error) {
	var extra struct {
		EndSession string `json:"end_session_endpoint"`
	}
	if err := found.Claims(&extra); err != nil {
		return nil, fmt.Errorf("read the identity provider's configuration: %w", err)
	}
	endSession, err := url.Parse(extra.EndSession)
	if err != nil || endSession.Host == "" {
		return nil, errors.New("the identity provider has no end_session_endpoint, so nobody could sign out")
	}
	endpoint := found.Endpoint()
	// The default of OpenID Connect. Trying out what works would send a code twice.
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	return &Provider{
		client: client,
		oauth: oauth2.Config{
			ClientID: settings.ClientID, ClientSecret: settings.ClientSecret.Reveal(), Endpoint: endpoint,
			RedirectURL: publicURL + callbackPath, Scopes: settings.Scopes,
		},
		idTokens:     found.Verifier(&oidc.Config{ClientID: settings.ClientID, Now: now.Now}),
		accessTokens: found.Verifier(&oidc.Config{ClientID: settings.Audience, Now: now.Now}),
		endSession:   endSession,
		afterSignOut: publicURL + signedOutPath,
		clientID:     settings.ClientID,
	}, nil
}

// signInURL returns where to send the browser.
func (p *Provider) signInURL(attempt loginAttempt) string {
	return p.oauth.AuthCodeURL(attempt.state, oidc.Nonce(attempt.nonce), oauth2.S256ChallengeOption(attempt.verifier.Reveal()))
}

// redeem turns the code that the browser brought back into claims. It also returns the
// ID token, which signing out needs.
func (p *Provider) redeem(ctx context.Context, code, verifier, nonce string) (claims Claims, idToken string, err error) {
	ctx = oidc.ClientContext(ctx, p.client)
	response, err := p.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Claims{}, "", fmt.Errorf("redeem the code: %w", err)
	}
	idToken, ok := response.Extra("id_token").(string)
	if !ok {
		return Claims{}, "", errors.New("the identity provider returned no ID token")
	}
	token, err := p.idTokens.Verify(ctx, idToken)
	if err != nil {
		return Claims{}, "", fmt.Errorf("verify the ID token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(token.Nonce), []byte(nonce)) != 1 {
		return Claims{}, "", errors.New("the ID token belongs to another login")
	}
	claims, err = claimsOf(token)
	return claims, idToken, err
}

// verifyBearer checks an access token.
func (p *Provider) verifyBearer(ctx context.Context, raw string) (Claims, error) {
	token, err := p.accessTokens.Verify(ctx, raw)
	if err != nil {
		return Claims{}, err
	}
	claims, err := claimsOf(token)
	if err != nil {
		return Claims{}, err
	}
	// By default, the audience of the Portal's ID tokens is the one required here. But
	// they are no credentials: signing out puts them into a URL.
	if claims.TokenType == "ID" || claims.AuthorizedParty == p.clientID {
		return Claims{}, errors.New("the token is not an access token for calling the Portal")
	}
	return claims, nil
}

// signOutURL returns where to send the browser to end its session with the provider.
// Without an ID token, the provider asks the user to confirm.
func (p *Provider) signOutURL(idToken string) string {
	address := *p.endSession
	query := address.Query()
	if idToken != "" {
		query.Set("id_token_hint", idToken)
	} else {
		query.Set("client_id", p.clientID)
	}
	query.Set("post_logout_redirect_uri", p.afterSignOut)
	address.RawQuery = query.Encode()
	return address.String()
}
