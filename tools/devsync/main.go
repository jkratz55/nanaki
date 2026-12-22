// Command devsync stands in for Argo CD on a developer's machine (SPEC §19.6). It
// applies what the fleet repository says about one cluster, and deletes what is no
// longer there.
//
// Usage, after "make dev-up":
//
//	go run ./tools/devsync
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/logging/kubelog"
)

type options struct {
	fleet      fleet
	kubeconfig string
	interval   time.Duration
	once       bool
}

func main() {
	var options options
	flag.StringVar(&options.fleet.repository, "repository", ".dev/fleet.git", "path of the bare fleet repository")
	flag.StringVar(&options.fleet.branch, "branch", "main", "branch to apply")
	flag.StringVar(&options.fleet.directory, "directory", "clusters/dev", "directory of the cluster in the repository")
	// Not the current context of kubectl, which may well be a cluster that matters.
	flag.StringVar(&options.kubeconfig, "kubeconfig", ".dev/kubeconfig", "path of the kubeconfig of the cluster")
	flag.DurationVar(&options.interval, "interval", 2*time.Second, "how often to look for new commits")
	flag.BoolVar(&options.once, "once", false, "apply the current commit and exit")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, options)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "devsync:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, options options) error {
	logger, _, err := logging.New(logging.Config{Level: "info", Format: logging.FormatConsole, Component: "devsync"})
	if err != nil {
		return err
	}
	kubelog.Install(logger)
	config, err := clientcmd.BuildConfigFromFlags("", options.kubeconfig)
	if err != nil {
		return err
	}
	kube, err := client.New(config, client.Options{})
	if err != nil {
		return fmt.Errorf("connect to the cluster of %s: %w", options.kubeconfig, err)
	}
	syncer := newSyncer(kube, options.fleet, logger)
	if options.once {
		return syncer.sync(ctx)
	}
	logger.Info("watching the fleet repository", zap.String("repository", options.fleet.repository),
		zap.String("directory", options.fleet.directory), zap.String("server", config.Host))
	syncer.run(ctx, options.interval)
	return nil
}
