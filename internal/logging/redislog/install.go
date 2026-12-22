package redislog

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// Install makes logger the destination for go-redis's internal log output, under
// the name "redis". The library does not say how important a message is; most
// concern connections it lost, so all are logged at debug.
//
// It changes process-wide state in go-redis. Call it once, from main.
func Install(logger *zap.Logger) {
	redis.SetLogger(bridge{logger: logger.Named("redis").WithOptions(zap.AddCallerSkip(1))})
}

type bridge struct {
	logger *zap.Logger
}

// Printf implements the interface go-redis logs through.
func (b bridge) Printf(_ context.Context, format string, arguments ...any) {
	b.logger.Debug(fmt.Sprintf(format, arguments...))
}
