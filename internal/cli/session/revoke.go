package session

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/jkratz55/nanaki/internal/cli/settings"
)

// Revoke tells the provider to end the session of a refresh token (RFC 7009). Providers that
// cannot do that are left alone.
func Revoke(ctx context.Context, httpClient *http.Client, credentials settings.Credentials) error {
	if credentials.RevocationURL == "" || credentials.RefreshToken.IsEmpty() {
		return nil
	}
	form := url.Values{
		"client_id": {credentials.ClientID}, "token": {credentials.RefreshToken.Reveal()}, "token_type_hint": {"refresh_token"},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, credentials.RevocationURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("end the session at the identity provider: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("end the session at the identity provider: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("end the session at the identity provider: it answered %s", response.Status)
	}
	return nil
}
