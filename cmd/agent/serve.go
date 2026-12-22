package main

import (
	"context"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/agent/stream"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/buildinfo"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/ops"
)

// noInstances stands in for the inventory until WP-31.
type noInstances struct{}

// Instances returns nothing.
func (noInstances) Instances() []*agentpb.Instance { return nil }

// serve runs the Agent until the context is over.
func serve(
	ctx context.Context, settings config.Config, capabilities inventory.Capabilities, level zap.AtomicLevel, logger *zap.Logger,
) error {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	health := ops.NewHealth()
	opsServer, err := ops.NewServer(ctx, settings.Ops.Address, health, registry, level, logger)
	if err != nil {
		return err
	}
	client := stream.NewClient(settings.Portal, newHello(settings, capabilities), stream.Dependencies{
		Outbox: stream.NewOutbox(registry), Inventory: noInstances{}, Metrics: registry, Logger: logger,
	})
	logger.Info("starting", logging.Cluster(settings.ClusterName), zap.String("portal", settings.Portal.Address))

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var background sync.WaitGroup
	background.Go(func() { client.Run(ctx) })
	// Being connected is no condition: a restart would not bring the Portal back.
	health.Started()
	err = opsServer.Run(ctx)
	stop()
	background.Wait()
	return err
}

// newHello describes this Agent to the Portal.
func newHello(settings config.Config, capabilities inventory.Capabilities) *agentpb.Hello {
	return &agentpb.Hello{
		ClusterName: settings.ClusterName, AgentVersion: buildinfo.Get().Version, KubernetesVersion: capabilities.KubernetesVersion,
		Capabilities: &agentpb.AgentCapabilities{
			RedisInstanceCrd: capabilities.RedisInstances,
			DragonflyCrd:     capabilities.Dragonflies,
			CertManagerCrd:   capabilities.Certificates,
			WatchNamespaces:  settings.WatchNamespaces,
		},
	}
}
