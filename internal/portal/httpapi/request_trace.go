package httpapi

import (
	"net/http"

	"github.com/labstack/echo/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// traceRequests makes a span of every request to the API and for signing in. It belongs to
// the trace that a gateway may have begun. Files of the web application would only be in
// the way, and an event stream says nothing before it ends, hours later.
func traceRequests(tracer trace.Tracer) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			request := c.Request()
			route, method := routeOf(c)
			if isWebPath(request.URL.Path) || route == eventsRoute {
				return next(c)
			}
			ctx := propagation.TraceContext{}.Extract(request.Context(), propagation.HeaderCarrier(request.Header))
			ctx, span := tracer.Start(ctx, method+" "+route, trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(
				attribute.String("http.request.method", method), attribute.String("http.route", route),
				attribute.String("nanaki.request_id", c.Response().Header().Get(echo.HeaderXRequestID))))
			defer span.End()
			c.SetRequest(request.WithContext(ctx))
			err := next(c)
			status, _ := answerTo(c)
			span.SetAttributes(attribute.Int("http.response.status_code", status))
			if status >= http.StatusInternalServerError {
				span.SetStatus(codes.Error, "")
			}
			return err
		}
	}
}
