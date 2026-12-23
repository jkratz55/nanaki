package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"go.uber.org/zap"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agent/commands"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/agent/sampler"
	"github.com/jkratz55/nanaki/internal/agent/stream"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/buildinfo"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/ops"
)

// capabilityCheckInterval is how often to look for APIs that were installed or removed.
const capabilityCheckInterval = 5 * time.Minute

// serve runs the Agent until the context is over.
func serve(
	ctx context.Context, settings config.Config, cluster cluster, level zap.AtomicLevel, logger *zap.Logger,
) error {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	health := ops.NewHealth()
	opsServer, err := ops.NewServer(ctx, settings.Ops.Address, health, registry, level, logger)
	if err != nil {
		return err
	}
	outbox := stream.NewOutbox(registry)
	instances, err := inventory.New(settings, inventory.Dependencies{
		Kubernetes: cluster.config, Capabilities: cluster.capabilities, Outbox: outbox, Metrics: registry, Logger: logger,
	})
	if err != nil {
		return err
	}
	live, err := client.New(cluster.config, client.Options{Scheme: inventory.NewScheme()})
	if err != nil {
		return err
	}
	clientset, err := corev1client.NewForConfig(cluster.config)
	if err != nil {
		return err
	}
	resolver := access.NewResolver(live, instances.Cached(), settings.ClusterDomain)
	samples := sampler.New(settings.Sampler, sampler.Dependencies{
		Inventory: instances, Outbox: outbox, Resolver: resolver, Metrics: registry, Logger: logger,
	})
	dispatcher := commands.New(settings.Commands, commands.Dependencies{
		Inventory: instances, Outbox: outbox, Resolver: resolver, Kubernetes: live, Pods: clientset, Metrics: registry, Logger: logger,
	})
	portal := stream.NewClient(settings.Portal, newHello(settings, cluster.capabilities), stream.Dependencies{
		Outbox: outbox, Inventory: instances, Sampler: samples, Commands: dispatcher, Metrics: registry, Logger: logger,
	})
	monitor := foreignapi.NewCapabilityMonitor(cluster.discover, cluster.capabilities, capabilityCheckInterval, logger)
	logger.Info("starting", logging.Cluster(settings.ClusterName), zap.String("portal", settings.Portal.Address))

	return runAll(ctx, opsServer.Run, instances.Run, monitor.Start, func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return nil
		case <-instances.Synced(): // Before that, the Portal would take all instances for removed.
		}
		// Being connected is no condition: a restart would not bring the Portal back.
		health.Started()
		var background sync.WaitGroup
		background.Go(func() { samples.Run(ctx) })
		background.Go(func() { dispatcher.Run(ctx) })
		portal.Run(ctx)
		background.Wait()
		return nil
	})
}

// runAll runs all parts of the program until the context is over or one of them ends. It
// returns when all have ended.
func runAll(ctx context.Context, parts ...func(context.Context) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	results := make([]error, len(parts))
	var running sync.WaitGroup
	for i, run := range parts {
		running.Go(func() {
			defer stop()
			results[i] = run(ctx)
		})
	}
	running.Wait()
	return errors.Join(results...)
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
