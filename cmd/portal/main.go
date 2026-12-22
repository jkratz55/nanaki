// Command portal serves the Nanaki web UI, REST API and agent hub (SPEC §13).
//
// The servers for users and Agents do not exist yet; so far it keeps the database in
// order and answers health checks (SPEC §21).
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/buildinfo"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var configFile string
	serve := newServeCommand(&configFile)
	root := &cobra.Command{
		Use:           "portal",
		Short:         "Self-service portal for Redis and Dragonfly",
		Version:       buildinfo.Get().String(),
		RunE:          serve.RunE,
		SilenceUsage:  true, // Most errors are not about how the command was called.
		SilenceErrors: true, // Printed below.
	}
	root.SetVersionTemplate("nanaki-portal {{.Version}}\n")
	root.PersistentFlags().StringVar(&configFile, "config", "", "path of the configuration file")
	root.AddCommand(serve, newMigrateCommand(&configFile))
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "nanaki-portal:", err)
		stop()
		os.Exit(1) //nolint:gocritic // stop, the only deferred call, has run.
	}
}
