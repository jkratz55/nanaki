package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/jkratz55/nanaki/internal/cli/settings"
	"github.com/jkratz55/nanaki/internal/secret"
)

// ErrRefused means that somebody has declined the login at the provider.
var ErrRefused = errors.New("the login was declined")

// ErrTooLate means that nobody has entered the code in time.
var ErrTooLate = errors.New("the code has expired")

// Client says how the CLI is known to an identity provider.
type Client struct {
	IssuerURL string
	ID        string
	Scopes    []string
}

// Invitation is what somebody needs to sign in with their browser, on any device.
type Invitation struct {
	URL  string
	Code string
	// DirectURL already contains the code. It is empty if the provider has no such page.
	DirectURL string
}

// SignIn runs the OAuth device flow: invite tells the user where to sign in, and SignIn
// waits until they have done so.
func SignIn(ctx context.Context, httpClient *http.Client, client Client, invite func(Invitation)) (settings.Credentials, error) {
	if _, err := settings.ParseServerURL(client.IssuerURL); err != nil {
		return settings.Credentials{}, fmt.Errorf("the identity provider: %w", err)
	}
	ctx = oidc.ClientContext(ctx, httpClient) // Also for oauth2, which uses the same key.
	provider, err := oidc.NewProvider(ctx, client.IssuerURL)
	if err != nil {
		return settings.Credentials{}, fmt.Errorf("ask the identity provider for its addresses: %w", err)
	}
	var more struct {
		RevocationURL string `json:"revocation_endpoint"`
	}
	if err := provider.Claims(&more); err != nil {
		return settings.Credentials{}, fmt.Errorf("read the addresses of the identity provider: %w", err)
	}
	config := oauth2.Config{ClientID: client.ID, Scopes: client.Scopes, Endpoint: provider.Endpoint()}
	config.Endpoint.AuthStyle = oauth2.AuthStyleInParams // The CLI is a public client.
	if config.Endpoint.DeviceAuthURL == "" {
		return settings.Credentials{}, errors.New("the identity provider does not support logins from a terminal (OAuth device flow)")
	}

	device, err := config.DeviceAuth(ctx)
	if err != nil {
		return settings.Credentials{}, fmt.Errorf("begin the login: %w", describe(err))
	}
	invite(Invitation{URL: device.VerificationURI, Code: device.UserCode, DirectURL: device.VerificationURIComplete})
	token, err := config.DeviceAccessToken(ctx, device)
	if err != nil {
		return settings.Credentials{}, waitingError(ctx, err)
	}
	return settings.Credentials{
		AccessToken: secret.New(token.AccessToken), RefreshToken: secret.New(token.RefreshToken), Expiry: token.Expiry,
		ClientID: client.ID, TokenURL: config.Endpoint.TokenURL, RevocationURL: more.RevocationURL,
	}, nil
}

// waitingError says why waiting for the user has ended without a token.
func waitingError(ctx context.Context, err error) error {
	var answer *oauth2.RetrieveError
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, context.DeadlineExceeded): // The code's, because ctx has not ended.
		return ErrTooLate
	case errors.As(err, &answer) && answer.ErrorCode == "expired_token":
		return ErrTooLate
	case errors.As(err, &answer) && answer.ErrorCode == "access_denied":
		return ErrRefused
	default:
		return fmt.Errorf("wait for the login: %w", describe(err))
	}
}

// describe shortens an answer of the provider, which could contain anything, to what the
// standard says is meant for people.
func describe(err error) error {
	var answer *oauth2.RetrieveError
	if !errors.As(err, &answer) {
		return err
	}
	if answer.ErrorCode == "" {
		return fmt.Errorf("the identity provider answered %s", answer.Response.Status)
	}
	return fmt.Errorf("the identity provider answered %s: %s", answer.ErrorCode, answer.ErrorDescription)
}
