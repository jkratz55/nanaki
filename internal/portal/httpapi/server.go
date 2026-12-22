package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/logging/echolog"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

const (
	basePath          = "/api/v1"
	readHeaderTimeout = 5 * time.Second
	drainTimeout      = 30 * time.Second
)

// Dependencies is what the Server works with.
type Dependencies struct {
	Store         *db.Store
	Authenticator *auth.Authenticator
	Login         *auth.LoginHandler
	Logger        *zap.Logger
}

// Server serves the API.
type Server struct {
	echo     *echo.Echo
	listener net.Listener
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
	router.Use(identifyRequest(logger), middleware.Recover()) //nolint:contextcheck // The same.
	dependencies.Login.Register(router.Group("/auth"), dependencies.Authenticator.Middleware)

	sessions := &sessionHandler{store: dependencies.Store, oidc: settings.Auth.OIDC}
	routes := apigen.ServerInterfaceWrapper{Handler: apigen.NewStrictHandler(api{sessionHandler: sessions}, nil)}
	// The only route of the API that needs no caller: the CLI asks it how to sign in.
	router.GET(basePath+"/auth/config", routes.GetAuthConfig)
	router.GET(basePath+"/me", routes.GetMe, dependencies.Authenticator.Middleware)

	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", settings.HTTP.Address)
	if err != nil {
		return nil, fmt.Errorf("HTTP listener: %w", err)
	}
	return &Server{echo: router, listener: listener, logger: logger}, nil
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
			c.SetRequest(request.WithContext(logging.WithContext(request.Context(), logger.With(logging.RequestID(id)))))
			return next(c)
		}
	}
}

// api collects the handlers of the API's operations. Those that do not exist yet have
// no route (WP-23).
type api struct {
	apigen.StrictServerInterface
	sessionHandler *sessionHandler
}

// GetMe returns the calling user.
func (a api) GetMe(ctx context.Context, request apigen.GetMeRequestObject) (apigen.GetMeResponseObject, error) {
	return a.sessionHandler.getMe(ctx, request)
}

// GetAuthConfig returns what a client needs to sign in.
func (a api) GetAuthConfig(
	ctx context.Context, request apigen.GetAuthConfigRequestObject,
) (apigen.GetAuthConfigResponseObject, error) {
	return a.sessionHandler.getAuthConfig(ctx, request)
}
