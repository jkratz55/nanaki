// Package echolog routes the log output of the Echo web framework into
// Nanaki's zap logger.
//
// Echo v5 logs through a *slog.Logger. This is the only package that may import
// log/slog; the Portal assigns the result to Echo's Logger field and never uses
// slog itself.
package echolog
