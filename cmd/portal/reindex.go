package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
)

func newReindexCommand(configFile *string) *cobra.Command {
	return &cobra.Command{
		Use:   "reindex",
		Short: "Read the whole fleet repository again",
		Long: "Read the whole fleet repository again, and create or correct what the Portal knows about its instances.\n" +
			"Use it after the database was lost, once the catalog is imported. The Portal may be running.",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			run := func(ctx context.Context, settings config.Config, store *db.Store, logger *zap.Logger) error {
				if err := settings.Validate(); err != nil {
					return err
				}
				return reindex(ctx, settings, store, logger, command.OutOrStdout())
			}
			return withStore(command.Context(), *configFile, run)
		},
	}
}

// reindex does what the job of a running Portal does, but looks at every file.
func reindex(ctx context.Context, settings config.Config, store *db.Store, logger *zap.Logger, output io.Writer) (err error) {
	// The Portal may be using the clone in the working directory.
	if err := os.MkdirAll(settings.GitOps.WorkDir, 0o750); err != nil {
		return fmt.Errorf("gitops.workDir: %w", err)
	}
	directory, err := os.MkdirTemp(settings.GitOps.WorkDir, "reindex-*")
	if err != nil {
		return fmt.Errorf("gitops.workDir: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(directory)) }()
	settings.GitOps.WorkDir = directory
	registry := prometheus.NewRegistry()
	fleet, err := openFleet(ctx, settings, noop.NewTracerProvider().Tracer(""), registry, logger)
	if err != nil {
		return err
	}

	unlock, err := db.NewLocker(store).Lock(ctx, indexerJob)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	if err := store.ForgetIndexedCommit(ctx); err != nil {
		return err
	}
	if err := fleet.indexer(settings, store, registry, logger).Run(ctx); err != nil {
		return err
	}
	return describeIndex(ctx, store, output)
}

// describeIndex prints what has come of it.
func describeIndex(ctx context.Context, store *db.Store, output io.Writer) error {
	state, err := store.GetGitState(ctx)
	if err != nil {
		return err
	}
	paths, err := store.ListFleetPaths(ctx)
	if err != nil {
		return err
	}
	warnings, err := store.ListIndexerWarnings(ctx)
	if err != nil {
		return err
	}
	if state.Head == nil {
		return errors.New("the fleet repository was not read")
	}
	if _, err := fmt.Fprintf(output, "Commit %s: %d instances, %d warnings\n", *state.Head, len(paths), len(warnings)); err != nil {
		return err
	}
	for _, warning := range warnings {
		if _, err := fmt.Fprintf(output, "%s: %s\n", warning.Path, warning.Message); err != nil {
			return err
		}
	}
	return nil
}
