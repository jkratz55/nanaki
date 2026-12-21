// Package logging builds the zap logger every Nanaki binary uses and defines
// the conventions around it (SPEC §4.2.7).
//
// Each main calls New once and passes the *zap.Logger down through
// constructors; there is no global logger. A unit of work (a request, a
// reconcile, a command) stores a child logger in its context with WithContext,
// and code further down retrieves it with FromContext. Field keys that appear
// in more than one place are defined once, as functions in fields.go.
//
// Libraries that have their own logging interface are connected to the same
// core by the subpackages kubelog, echolog and grpclog. They are separate
// packages so that a binary links only the libraries it uses.
package logging
