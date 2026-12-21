// Package grpclog routes the log output of grpc-go into Nanaki's zap logger.
//
// It covers the library's own diagnostics only. Sessions and messages are
// logged by the code that owns them, in the Portal's hub and the Agent's stream.
package grpclog
