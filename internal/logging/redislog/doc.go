// Package redislog routes the log output of go-redis into Nanaki's zap logger.
//
// It covers the library's own diagnostics only. Failed commands are returned as
// errors and reported by whoever sent them.
package redislog
