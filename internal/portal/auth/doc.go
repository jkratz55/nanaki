// Package auth finds out who is calling (SPEC §13.3).
//
// Browsers sign in with OpenID Connect through LoginHandler and get a session cookie.
// The CLI signs in by itself and sends an access token with every request. The
// Authenticator accepts either and returns the Caller. Who may do what is decided by
// package authz.
package auth
