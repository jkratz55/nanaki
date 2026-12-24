package httpapi

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/auth"
)

// identifyRequest gives every request an ID and a logger that knows it. A client may
// choose the ID if it is a UUID; anything else could forge log lines.
func identifyRequest(logger *zap.Logger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			request := c.Request()
			id := naming.NewID()
			if chosen, err := uuid.Parse(request.Header.Get(echo.HeaderXRequestID)); err == nil {
				id = chosen.String()
			}
			c.Response().Header().Set(echo.HeaderXRequestID, id)
			ctx := logging.WithContext(request.Context(), logger.With(logging.RequestID(id)))
			c.SetRequest(request.WithContext(withOrigin(ctx, c)))
			return next(c)
		}
	}
}

// requestMetrics counts and times the requests (SPEC §18.2).
type requestMetrics struct {
	total    *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func newRequestMetrics(registerer prometheus.Registerer) *requestMetrics {
	m := &requestMetrics{
		total: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_portal_http_requests_total", Help: "HTTP requests answered.",
		}, []string{"route", "method", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "nanaki_portal_http_request_duration_seconds", Help: "How long HTTP requests took.",
			Buckets: prometheus.DefBuckets,
		}, []string{"route", "method"}),
	}
	registerer.MustRegister(m.total, m.duration)
	return m
}

// observeRequests logs and counts every request once it has been answered. It writes
// the answer to errors itself, because the status is not known before.
//
// The log contains neither headers nor bodies nor the query, in which the identity
// provider passes on the code of a login.
func (m *requestMetrics) observeRequests(logger *zap.Logger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			started := time.Now()
			if err := next(c); err != nil {
				c.Echo().HTTPErrorHandler(c, err)
			}
			elapsed := time.Since(started)

			request := c.Request()
			status, size := answerTo(c)
			route, method := routeOf(c)
			m.total.WithLabelValues(route, method, strconv.Itoa(status)).Inc()
			if route != eventsRoute { // How long somebody has a page open says nothing about the Portal.
				m.duration.WithLabelValues(route, method).Observe(elapsed.Seconds())
			}

			fields := []zap.Field{
				zap.String("method", request.Method), zap.String("path", request.URL.Path), zap.String("route", route),
				zap.Int("status", status), zap.Int64("size", size), zap.Duration("duration_seconds", elapsed), zap.String("remote_ip", c.RealIP()),
			}
			if caller, ok := auth.CallerFrom(request.Context()); ok {
				fields = append(fields, logging.UserID(caller.UserID))
			}
			level := zapcore.InfoLevel
			if isWebPath(request.URL.Path) {
				level = zapcore.DebugLevel // One page consists of many files.
			}
			logging.FromContext(request.Context(), logger).Log(level, "request", fields...)
			return nil
		}
	}
}

// answerTo returns the status and the size of the answer to a request.
func answerTo(c *echo.Context) (status int, size int64) {
	if response, err := echo.UnwrapResponse(c.Response()); err == nil && response.Committed {
		return response.Status, response.Size
	}
	return http.StatusOK, 0
}

// routeOf returns the labels of a request for metrics. There must not be one for
// everything that clients come up with.
func routeOf(c *echo.Context) (route, method string) {
	method = c.Request().Method
	known := []string{
		http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions,
	}
	if !slices.Contains(known, method) {
		method = "other"
	}
	switch {
	case c.Path() != "" && c.RouteInfo().Method != echo.RouteNotFound:
		return c.Path(), method
	case isWebPath(c.Request().URL.Path):
		return "web", method
	default:
		return "none", method
	}
}
