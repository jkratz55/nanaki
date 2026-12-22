package ops

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"
)

const (
	readHeaderTimeout = 5 * time.Second
	shutdownTimeout   = 5 * time.Second
)

// Server serves the endpoints.
type Server struct {
	handler  http.Handler
	listener net.Listener
	logger   *zap.Logger
}

// NewServer opens the listener, so that a port that is taken is noticed at once. Run
// starts serving. The log level is an http.Handler, such as zap.AtomicLevel.
func NewServer(
	ctx context.Context, address string, health *Health, metrics prometheus.Gatherer, logLevel http.Handler, logger *zap.Logger,
) (*Server, error) {
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("ops listener: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", serveAlive)
	mux.HandleFunc("GET /readyz", health.serveReady)
	mux.Handle("GET /metrics", promhttp.HandlerFor(metrics, promhttp.HandlerOpts{}))
	mux.Handle("/loglevel", logLevel)
	return &Server{handler: mux, listener: listener, logger: logger.Named("ops")}, nil
}

// Address returns the address that the server listens on.
func (s *Server) Address() string {
	return s.listener.Addr().String()
}

// Run serves until the context is over.
func (s *Server) Run(ctx context.Context) error {
	server := &http.Server{
		Handler: s.handler, ReadHeaderTimeout: readHeaderTimeout, ErrorLog: zap.NewStdLog(s.logger),
	}
	stop := context.AfterFunc(ctx, func() {
		ending, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		_ = server.Shutdown(ending) // Late requests are cut off.
	})
	defer stop()
	s.logger.Info("serving health checks and metrics", zap.String("address", s.Address()))
	if err := server.Serve(s.listener); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("ops listener: %w", err)
	}
	return nil
}
