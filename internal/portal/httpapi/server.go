package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/logging/echolog"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/clientip"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/events"
)

const (
	basePath     = "/api/v1"
	drainTimeout = 30 * time.Second
	maxBodyBytes = 1 << 20
	// requestTimeout is how long a request may take. Only the stream of events lasts longer.
	requestTimeout = time.Minute
)

// connectionLimits say how long a client may keep a connection busy.
type connectionLimits struct {
	header time.Duration // to send the header of a request
	read   time.Duration // to send all of it
	// write is how long after the header the answer has to be complete. The stream of events
	// sets a limit of its own for each event.
	write time.Duration
	idle  time.Duration // between two requests
}

var defaultLimits = connectionLimits{
	header: 5 * time.Second, read: 30 * time.Second, write: requestTimeout + 30*time.Second, idle: 2 * time.Minute,
}

// Dependencies is what the Server works with.
type Dependencies struct {
	Store         *db.Store
	Events        *events.Broker
	Authenticator *auth.Authenticator
	Login         *auth.LoginHandler
	Metrics       prometheus.Registerer
	Tracer        trace.Tracer
	Web           fs.FS        // the built web application; nil if there is none
	Development   http.Handler // of everything below /dev, where nobody has to sign in; nil except in devMode
	Logger        *zap.Logger
}

// Server serves the API and the web application.
type Server struct {
	echo     *echo.Echo
	listener net.Listener
	stopping chan struct{} // closed when Run begins to stop
	logger   *zap.Logger
}

// NewServer opens the listener, so that a port that is taken is noticed at once. Run
// starts serving.
func NewServer(ctx context.Context, settings config.Config, dependencies Dependencies) (*Server, error) {
	logger := dependencies.Logger.Named("http")
	extractIP, err := clientip.NewExtractor(settings.HTTP.TrustedProxyCIDRs)
	if err != nil {
		return nil, err
	}
	router := echo.NewWithConfig(echo.Config{
		Logger: echolog.New(logger), IPExtractor: extractIP,
		HTTPErrorHandler: newErrorHandler(logger), //nolint:contextcheck // It uses the request's context.
	})
	router.Use(
		identifyRequest(logger),                                         //nolint:contextcheck // It uses the request's context.
		traceRequests(dependencies.Tracer),                              //nolint:contextcheck // It uses the request's context.
		newRequestMetrics(dependencies.Metrics).observeRequests(logger), //nolint:contextcheck // It uses the request's context.
		middleware.Recover(),
		middleware.BodyLimit(maxBodyBytes),
		limitTime(requestTimeout), //nolint:contextcheck // It uses the context of each request.
		setSecurityHeaders(settings.Auth.Session.SecureCookie),
	)
	if dependencies.Web != nil {
		router.Use(serveWeb(dependencies.Web))
	}
	dependencies.Login.Register(router.Group("/auth", loginLimit.middleware(byAddress)), dependencies.Authenticator.Middleware)
	if dependencies.Development != nil {
		router.Any("/dev/*", echo.WrapHandler(dependencies.Development))
	}
	(&webhookHandler{settings: settings.GitOps, store: dependencies.Store, logger: logger}).register(router)
	stopping := make(chan struct{})
	handler, stream := newAPI(settings, dependencies, stopping), newEventsHandler(dependencies, stopping)
	if err := registerAPI(router, handler, stream, dependencies.Authenticator.Middleware); err != nil {
		return nil, err
	}

	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", settings.HTTP.Address)
	if err != nil {
		return nil, fmt.Errorf("HTTP listener: %w", err)
	}
	return &Server{echo: router, listener: listener, stopping: stopping, logger: logger}, nil
}

// limitTime ends requests that take too long, for example because the database does not answer.
func limitTime(limit time.Duration) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if c.Request().URL.Path == eventsRoute {
				return next(c)
			}
			ctx, cancel := context.WithTimeout(c.Request().Context(), limit)
			defer cancel()
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}

// Address returns the address that the server listens on.
func (s *Server) Address() string {
	return s.listener.Addr().String()
}

func newHTTPServer(handler http.Handler, limits connectionLimits, logger *zap.Logger) *http.Server {
	return &http.Server{
		Handler: handler, ReadHeaderTimeout: limits.header, ReadTimeout: limits.read, WriteTimeout: limits.write, IdleTimeout: limits.idle,
		ErrorLog: zap.NewStdLog(logger),
	}
}

// Run serves until the context is over, and then finishes the requests in progress.
func (s *Server) Run(ctx context.Context) error {
	server := newHTTPServer(s.echo, defaultLimits, s.logger)
	drained := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(drained)
		close(s.stopping)
		ending, cancel := context.WithTimeout(context.WithoutCancel(ctx), drainTimeout)
		defer cancel()
		if err := server.Shutdown(ending); err != nil {
			s.logger.Warn("requests cut off", zap.Error(err))
			_ = server.Close()
		}
	})
	defer stop()
	s.logger.Info("serving the API", zap.String("address", s.Address()))
	if err := server.Serve(s.listener); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("HTTP listener: %w", err)
	}
	<-drained // Serve returns as soon as the draining starts.
	return nil
}
