package tracing

import (
	"context"
	"fmt"
	"os"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

const (
	endpointVariable = "OTEL_EXPORTER_OTLP_ENDPOINT"
	protocolVariable = "OTEL_EXPORTER_OTLP_PROTOCOL"
	protocol         = "http/protobuf"

	flushTimeout = 5 * time.Second
)

// Provider makes the tracers of the Portal.
type Provider struct {
	trace.TracerProvider
	sdk *sdktrace.TracerProvider // nil if there are no traces
}

// NewProvider returns a Provider. Without OTEL_EXPORTER_OTLP_ENDPOINT, its spans go nowhere
// and cost next to nothing. The libraries read the other variables of OpenTelemetry
// themselves, such as OTEL_TRACES_SAMPLER.
func NewProvider(ctx context.Context, version string) (*Provider, error) {
	if os.Getenv(endpointVariable) == "" {
		return &Provider{TracerProvider: noop.NewTracerProvider()}, nil
	}
	if chosen := os.Getenv(protocolVariable); chosen != "" && chosen != protocol {
		return nil, fmt.Errorf("%s: only %s is supported", protocolVariable, protocol)
	}
	exporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("export traces: %w", err)
	}
	about, err := resource.New(ctx,
		resource.WithAttributes(attribute.String("service.name", "nanaki-portal"), attribute.String("service.version", version)),
		resource.WithHost(), resource.WithTelemetrySDK(), resource.WithFromEnv()) // The last one wins.
	if err != nil {
		return nil, fmt.Errorf("describe the source of traces: %w", err)
	}
	sdk := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter), sdktrace.WithResource(about))
	return &Provider{TracerProvider: sdk, sdk: sdk}, nil
}

// Tracer returns the tracer for all of the Portal's own code.
func (p *Provider) Tracer() trace.Tracer {
	return p.TracerProvider.Tracer("github.com/jkratz55/nanaki")
}

// Close sends what has not been sent yet. What cannot be sent within a few seconds is lost.
func (p *Provider) Close(ctx context.Context) error {
	if p.sdk == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout)
	defer cancel()
	return p.sdk.Shutdown(ctx)
}
