package otellog

import (
	"go.opentelemetry.io/otel"
	"go.uber.org/zap"
)

// Install makes OpenTelemetry report its errors to logger. Usually the collector cannot be
// reached, which costs traces and nothing else.
func Install(logger *zap.Logger) {
	logger = logger.Named("otel")
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		logger.Warn("traces may be lost", zap.Error(err))
	}))
}
