// Command controller reconciles RedisInstance and InstanceCredential resources (SPEC §8).
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"go.uber.org/zap"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/jkratz55/nanaki/internal/buildinfo"
	"github.com/jkratz55/nanaki/internal/controller/chart"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/logging/kubelog"
	"github.com/jkratz55/nanaki/internal/logging/redislog"
)

func main() {
	var options options
	flag.StringVar(&options.configFile, "config", "", "path of the configuration file (required)")
	flag.StringVar(&options.metricsAddress, "metrics-bind-address", ":8080", "address of the metrics and /loglevel endpoints")
	flag.StringVar(&options.probeAddress, "health-probe-bind-address", ":8081", "address of the health endpoints")
	flag.BoolVar(&options.leaderElection, "leader-elect", true, "make sure that only one replica is active")
	flag.StringVar(&options.logLevel, "log-level", "info", "debug, info, warn or error")
	flag.StringVar(&options.logFormat, "log-format", "json", "json or console")
	showVersion := flag.Bool("version", false, "print the build version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("nanaki-controller", buildinfo.Get())
		return
	}
	if err := run(options); err != nil {
		fmt.Fprintln(os.Stderr, "nanaki-controller:", err)
		os.Exit(1)
	}
}

// options are the command line flags, and the environment variable that Kubernetes
// sets.
type options struct {
	configFile     string
	metricsAddress string
	probeAddress   string
	leaderElection bool
	logLevel       string
	logFormat      string
	namespace      string // the Controller's own
}

func run(options options) error {
	if options.configFile == "" {
		return errors.New("--config is required")
	}
	options.namespace = os.Getenv("POD_NAMESPACE")
	if options.namespace == "" {
		return errors.New("the environment variable POD_NAMESPACE must name the Controller's own namespace")
	}
	controllerConfig, err := config.Load(options.configFile, os.Environ())
	if err != nil {
		return err
	}
	logger, level, err := logging.New(logging.Config{
		Level: options.logLevel, Format: logging.Format(options.logFormat), Component: "controller", Version: buildinfo.Get().Version,
	})
	if err != nil {
		return err
	}
	defer func() { _ = logger.Sync() }() // Standard error cannot be synced everywhere.
	defer zap.RedirectStdLog(logger)()
	kubelog.Install(logger)
	redislog.Install(logger)

	manager, err := newManager(options, controllerConfig, level, logger)
	if err != nil {
		return err
	}
	logger.Info("starting", zap.String("namespace", options.namespace), zap.Strings("watch_namespaces", controllerConfig.WatchNamespaces))
	err = manager.Start(ctrl.SetupSignalHandler())
	if errors.Is(err, chart.ErrCapabilitiesChanged) {
		return nil // Kubernetes starts the container again.
	}
	return err
}
