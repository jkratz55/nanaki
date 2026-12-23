// Package session signs people in at the identity provider and keeps them signed in
// (SPEC §16.1). It knows the provider only; whether a Portal accepts the tokens is for the
// Portal to say.
//
// SignIn runs the OAuth device flow. A Source returns the access token for a request and gets
// a new one when it has expired. Revoke ends the session at the provider.
package session
