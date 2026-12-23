// Package settings keeps what the CLI remembers between two calls (SPEC §16.1): the
// Portals that somebody works with, each of which is called a context, and the tokens for
// them. Tokens have a file of their own that only its owner can read.
//
// The entry point is Open.
package settings
