// Package engine describes what can be done with instances of each engine: which
// operations and diagnostics exist, and where they are supported (SPEC §6.11).
//
// The Portal consults it before dispatching an operation and publishes it to the
// UI; the Agent consults it again before executing one. The subpackages contain
// the clients that actually talk to the engines.
package engine
