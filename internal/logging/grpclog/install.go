package grpclog

import (
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zapgrpc"
	"google.golang.org/grpc/grpclog"
)

// Install makes logger the destination for grpc-go's internal log output, under
// the name "grpc". The library reports every connection change at info, which
// repeats what Nanaki logs itself, so only warnings and errors are kept.
//
// It changes process-wide state in grpc-go, which is not synchronised. Call it
// once, from main, before using gRPC.
func Install(logger *zap.Logger) {
	quiet := logger.Named("grpc").WithOptions(zap.IncreaseLevel(zapcore.WarnLevel))
	grpclog.SetLoggerV2(zapgrpc.NewLogger(quiet))
}
