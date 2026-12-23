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
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/logging/echolog"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/events"
)

const (
	basePath          = "/api/v1"
	readHeaderTimeout = 5 * time.Second
	drainTimeout      = 30 * time.Second
	maxBodyBytes      = 1 << 20
)

// Dependencies is what the Server works with.
type Dependencies struct {
	Store         *db.Store
	Events        *events.Broker
	Authenticator *auth.Authenticator
	Login         *auth.LoginHandler
	Metrics       prometheus.Registerer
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
	extractIP, err := newIPExtractor(settings.HTTP.TrustedProxyCIDRs)
	if err != nil {
		return nil, err
	}
	router := echo.NewWithConfig(echo.Config{
		Logger: echolog.New(logger), IPExtractor: extractIP,
		HTTPErrorHandler: newErrorHandler(logger), //nolint:contextcheck // It uses the request's context.
	})
	router.Use(
		identifyRequest(logger), //nolint:contextcheck // It uses the request's context.
		newRequestMetrics(dependencies.Metrics).observeRequests(logger), //nolint:contextcheck // It uses the request's context.
		middleware.Recover(),
		middleware.BodyLimit(maxBodyBytes),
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

// Address returns the address that the server listens on.
func (s *Server) Address() string {
	return s.listener.Addr().String()
}

// Run serves until the context is over, and then finishes the requests in progress.
func (s *Server) Run(ctx context.Context) error {
	server := &http.Server{Handler: s.echo, ReadHeaderTimeout: readHeaderTimeout, ErrorLog: zap.NewStdLog(s.logger)}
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

// newIPExtractor returns what finds the address of a client. X-Forwarded-For counts
// only as far as trusted proxies have written it.
func newIPExtractor(trustedProxies []string) (echo.IPExtractor, error) {
	if len(trustedProxies) == 0 {
		return echo.ExtractIPDirect(), nil
	}
	// By default, Echo trusts every private address, which here is any other pod.
	options := []echo.TrustOption{echo.TrustLoopback(false), echo.TrustLinkLocal(false), echo.TrustPrivateNet(false)}
	for _, cidr := range trustedProxies {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			return nil, fmt.Errorf("http.trustedProxyCidrs: %w", err)
		}
		options = append(options, echo.TrustIPRange(network))
	}
	return echo.ExtractIPFromXFFHeader(options...), nil
}
