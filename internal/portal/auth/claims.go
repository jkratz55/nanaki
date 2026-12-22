package auth

import (
	"errors"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Claims is what the identity provider says about a user.
type Claims struct {
	Subject       string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"` // a missing claim counts as false
	Name          string `json:"name"`
	Username      string `json:"preferred_username"`

	AuthorizedParty string `json:"azp"` // the client the token was issued to
	TokenType       string `json:"typ"` // Keycloak's "Bearer" or "ID"
}

// claimsOf reads the claims of a token whose signature has been checked.
func claimsOf(token *oidc.IDToken) (Claims, error) {
	var claims Claims
	if err := token.Claims(&claims); err != nil {
		return Claims{}, err
	}
	if claims.Subject == "" {
		return Claims{}, errors.New("the token has no subject")
	}
	if claims.Email == "" {
		return Claims{}, errors.New("the token has no e-mail address")
	}
	return claims, nil
}

// displayName returns the best name there is.
func (c Claims) displayName() string {
	switch {
	case c.Name != "":
		return c.Name
	case c.Username != "":
		return c.Username
	default:
		return c.Email
	}
}
