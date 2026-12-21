// Package kubelog routes the log output of controller-runtime and client-go
// into Nanaki's zap logger.
//
// Only the Controller and the Agent import it. The Portal must not, because it
// links neither library (SPEC §4.1).
package kubelog
