package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/buildinfo"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/logging/grpclog"
	"github.com/jkratz55/nanaki/internal/logging/otellog"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/ops"
	"github.com/jkratz55/nanaki/internal/outbound"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/httpapi"
	"github.com/jkratz55/nanaki/internal/portal/hub"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/portal/jobs"
	"github.com/jkratz55/nanaki/internal/portal/metrics"
	"github.com/jkratz55/nanaki/internal/portal/operations"
	"github.com/jkratz55/nanaki/internal/portal/tracing"
	"github.com/jkratz55/nanaki/web"
)

// providerTimeout limits every request to the identity provider.
const providerTimeout = 10 * time.Second

func newServeCommand(configFile *string) *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Run the servers and background jobs (the default)",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			settings, err := config.Load(*configFile, os.Environ())
			if err != nil {
				return err
			}
			if err := settings.Validate(); err != nil {
				return err
			}
			logger, level, err := newLogger(settings.Log)
			if err != nil {
				return err
			}
			defer func() { _ = logger.Sync() }() // Standard error cannot be synced everywhere.
			defer zap.RedirectStdLog(logger)()
			grpclog.Install(logger)
			return serve(command.Context(), settings, level, logger)
		},
	}
}

func newLogger(settings config.LogConfig) (*zap.Logger, zap.AtomicLevel, error) {
	return logging.New(logging.Config{
		Level: settings.Level, Format: settings.Format, Component: "portal", Version: buildinfo.Get().Version,
	})
}

// serve runs the Portal until the context is over (SPEC §13.1). The ops listener is
// the first to start and the last to stop, so that Kubernetes always gets an answer.
func serve(ctx context.Context, settings config.Config, level http.Handler, logger *zap.Logger) error {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	health := ops.NewHealth()
	opsServer, err := ops.NewServer(ctx, settings.Ops.Address, health, registry, level, logger)
	if err != nil {
		return err
	}
	// If the ops listener fails, the Portal stops too.
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	opsContext, stopOps := context.WithCancel(context.WithoutCancel(ctx))
	opsStopped := make(chan error, 1)
	go func() {
		defer stop()
		opsStopped <- opsServer.Run(opsContext)
	}()

	err = run(ctx, settings, health, registry, logger)
	stopOps()
	return errors.Join(err, <-opsStopped)
}

// run does everything that needs the database and the identity provider.
func run(
	ctx context.Context, settings config.Config, health *ops.Health, registry *prometheus.Registry, logger *zap.Logger,
) error {
	hostname, err := os.Hostname()
	if err != nil {
		return fmt.Errorf("find out the host name: %w", err)
	}
	replicaID := naming.NewReplicaID(hostname)
	logger.Info("starting", zap.String("replica", replicaID))
	otellog.Install(logger)
	traces, err := tracing.NewProvider(ctx, buildinfo.Get().Version)
	if err != nil {
		return err
	}
	defer func() {
		if err := traces.Close(ctx); err != nil {
			logger.Warn("the last traces are lost", zap.Error(err))
		}
	}()
	store, err := openStore(ctx, settings.DB, replicaID, traces.Tracer(), logger)
	if err != nil {
		return err
	}
	defer store.Close()
	authenticator, err := newAuthenticator(ctx, settings, store, logger)
	if err != nil {
		return err
	}
	tracker := operations.NewTracker(store, settings.Operations, registry, logger)
	agents, err := hub.New(ctx, settings, hub.Dependencies{
		Store: store, Operations: tracker, ReplicaID: replicaID, Metrics: registry, Logger: logger,
	})
	if err != nil {
		return err
	}
	fleet, err := openFleet(ctx, settings, traces.Tracer(), registry, logger)
	if err != nil {
		return err
	}
	runner, err := jobs.NewRunner(db.NewLocker(store), registry, logger, append(tracker.Jobs(),
		jobs.NewRetention(store, settings.Retention, clock.System{}, logger), authenticator.CleanupJob(), agents.LivenessJob(),
		instances.NewCensus(store, settings.Dragonfly, registry).Job(),
		metrics.NewPartitionJob(store, settings.Retention.Metrics, clock.System{}, logger),
		fleet.workerJob(settings, replicaID, store, registry, logger),
		jobs.Job{Name: indexerJob, Every: settings.GitOps.PollInterval, Singleton: true, Limit: gitLimit, Run: fleet.indexer(settings, store, registry, logger).Run})...)
	if err != nil {
		return err
	}
	broker := events.NewBroker()
	listener := newListener(store, broker, agents, runner, logger)
	server, err := newHTTPServer(ctx, settings, httpapi.Dependencies{
		Store: store, Events: broker, Authenticator: authenticator, Login: auth.NewLoginHandler(store, authenticator),
		Metrics: registry, Tracer: traces.Tracer(), Development: fleet.development, Logger: logger,
	})
	if err != nil {
		return err
	}

	return runAll(ctx, health, readinessChecks(store, listener), logger,
		[]func(context.Context){listener.Run, runner.Run, func(ctx context.Context) { fleet.report(ctx, logger) }},
		[]func(context.Context) error{agents.Run, server.Run})
}

// runAll runs everything until the context is over. If one of the servers fails, everything
// else stops too.
func runAll(
	ctx context.Context, health *ops.Health, checks []ops.Check, logger *zap.Logger,
	background []func(context.Context), servers []func(context.Context) error,
) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var running sync.WaitGroup
	for _, run := range background {
		running.Go(func() { run(ctx) })
	}
	failures := make([]error, len(servers))
	for i, run := range servers {
		running.Go(func() {
			defer stop()
			failures[i] = run(ctx)
		})
	}
	health.Started(checks...)
	<-ctx.Done()
	health.Stopping()
	logger.Info("stopping")
	running.Wait()
	return errors.Join(failures...)
}

// newListener returns the listener for what other replicas, and other parts of this one,
// have to say.
func newListener(store *db.Store, broker *events.Broker, agents *hub.Hub, runner *jobs.Runner, logger *zap.Logger) *events.Listener {
	listener := events.NewListener(store.Connect, broker, logger)
	listener.Handle(events.ChannelEvents, agents.HandleEvent)
	listener.Handle(events.ChannelChanges, func(string) { runner.Wake(gitOpsJob) })
	listener.Handle(events.ChannelFleet, func(string) { runner.Wake(indexerJob) })
	listener.Handle(events.ChannelOps, agents.HandleOperations)
	return listener
}

func readinessChecks(store *db.Store, listener *events.Listener) []ops.Check {
	return []ops.Check{
		{Name: "database", Run: store.Ping},
		{Name: "notifications", Run: func(context.Context) error {
			if !listener.Connected() {
				return errors.New("not listening")
			}
			return nil
		}},
	}
}

// newHTTPServer adds the web application to the dependencies, if there is one in this build.
func newHTTPServer(ctx context.Context, settings config.Config, dependencies httpapi.Dependencies) (*httpapi.Server, error) {
	files, err := webFiles()
	if err != nil {
		return nil, err
	}
	if files == nil {
		dependencies.Logger.Info("this build contains no web application")
	}
	dependencies.Web = files
	return httpapi.NewServer(ctx, settings, dependencies)
}

// webFiles returns the web application, or nil in builds without it.
func webFiles() (fs.FS, error) {
	files, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return nil, fmt.Errorf("web application: %w", err)
	}
	if _, err := fs.Stat(files, "index.html"); errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // Documented above.
	}
	return files, nil
}

// newAuthenticator waits for the identity provider, without which nobody could sign in.
func newAuthenticator(
	ctx context.Context, settings config.Config, store *db.Store, logger *zap.Logger,
) (*auth.Authenticator, error) {
	client, err := outbound.NewClient(settings.TLS.ExtraCAFile, providerTimeout)
	if err != nil {
		return nil, fmt.Errorf("tls.extraCaFile: %w", err)
	}
	provider, err := auth.Discover(ctx, settings.Auth.OIDC, settings.HTTP.PublicURL, client, clock.System{}, logger.Named("auth"))
	if err != nil {
		return nil, err
	}
	return auth.NewAuthenticator(provider, store, settings.Auth, clock.System{}, logger), nil
}

// openStore connects to the database and makes sure that its schema is up to date.
func openStore(
	ctx context.Context, settings config.DBConfig, replicaID string, tracer trace.Tracer, logger *zap.Logger,
) (*db.Store, error) {
	store, err := db.Open(ctx, db.Options{URL: settings.URL, MaxConns: settings.MaxConns, ApplicationName: replicaID, Tracer: tracer})
	if err != nil {
		return nil, err
	}
	if err := prepareSchema(ctx, settings, store, logger); err != nil {
		store.Close()
		return nil, err
	}
	return store, nil
}

// prepareSchema applies migrations, or checks that somebody else has.
func prepareSchema(ctx context.Context, settings config.DBConfig, store *db.Store, logger *zap.Logger) error {
	migrator := db.NewMigrator(store, logger.Named("db"))
	if settings.AutoMigrate {
		return migrator.Apply(ctx)
	}
	pending, err := migrator.Pending(ctx)
	if err != nil {
		return err
	}
	if pending {
		return errors.New(`the database schema is out of date: run "portal migrate", or set db.autoMigrate`)
	}
	return nil
}
