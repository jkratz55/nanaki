// Command agent reports a cluster's instances to the Portal and runs operations on them (SPEC §11).
//
// So far it only connects. Instances, metrics and commands follow (SPEC §21).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"go.uber.org/zap"
	"k8s.io/client-go/discovery"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/buildinfo"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/logging/grpclog"
	"github.com/jkratz55/nanaki/internal/logging/kubelog"
)

func main() {
	configFile := flag.String("config", "", "path of the configuration file (required)")
	showVersion := flag.Bool("version", false, "print the build version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("nanaki-agent", buildinfo.Get())
		return
	}
	if err := run(*configFile); err != nil {
		fmt.Fprintln(os.Stderr, "nanaki-agent:", err)
		os.Exit(1)
	}
}

func run(configFile string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if configFile == "" {
		return errors.New("--config is required")
	}
	settings, err := config.Load(configFile, os.Environ())
	if err != nil {
		return err
	}
	logger, level, err := logging.New(logging.Config{
		Level: settings.Log.Level, Format: settings.Log.Format, Component: "agent", Version: buildinfo.Get().Version,
	})
	if err != nil {
		return err
	}
	defer func() { _ = logger.Sync() }() // Standard error cannot be synced everywhere.
	defer zap.RedirectStdLog(logger)()
	kubelog.Install(logger)
	grpclog.Install(logger)

	capabilities, err := discover()
	if err != nil {
		return err
	}
	logger.Info("discovered the cluster", zap.Any("capabilities", capabilities))
	return serve(ctx, settings, capabilities, level, logger)
}

func discover() (inventory.Capabilities, error) {
	restConfig, err := ctrl.GetConfig()
	if err != nil {
		return inventory.Capabilities{}, fmt.Errorf("find the Kubernetes API: %w", err)
	}
	client, err := discovery.NewDiscoveryClientForConfig(restConfig)
	if err != nil {
		return inventory.Capabilities{}, err
	}
	return inventory.DiscoverCapabilities(client)
}
