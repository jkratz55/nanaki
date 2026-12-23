package settings

import (
	"time"

	"github.com/jkratz55/nanaki/internal/secret"
)

// Credentials are the tokens for a Portal, and what it takes to get new ones.
type Credentials struct {
	AccessToken  secret.Value
	RefreshToken secret.Value // empty if the provider gave none
	Expiry       time.Time    // of the access token; zero if unknown

	ClientID      string
	TokenURL      string
	RevocationURL string // empty if the provider has none
}

// storedCredentials is how Credentials are written, which cannot be written themselves.
type storedCredentials struct {
	AccessToken   string    `json:"accessToken"`
	RefreshToken  string    `json:"refreshToken,omitempty"`
	Expiry        time.Time `json:"expiry,omitzero"`
	ClientID      string    `json:"clientId"`
	TokenURL      string    `json:"tokenUrl"`
	RevocationURL string    `json:"revocationUrl,omitempty"`
}

func store(credentials Credentials) storedCredentials {
	return storedCredentials{
		AccessToken: credentials.AccessToken.Reveal(), RefreshToken: credentials.RefreshToken.Reveal(), Expiry: credentials.Expiry,
		ClientID: credentials.ClientID, TokenURL: credentials.TokenURL, RevocationURL: credentials.RevocationURL,
	}
}

func (c storedCredentials) credentials() Credentials {
	return Credentials{
		AccessToken: secret.New(c.AccessToken), RefreshToken: secret.New(c.RefreshToken), Expiry: c.Expiry,
		ClientID: c.ClientID, TokenURL: c.TokenURL, RevocationURL: c.RevocationURL,
	}
}
