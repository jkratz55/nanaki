package main

import (
	"context"
	"os"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
)

func newMigrateCommand(configFile *string) *cobra.Command {
	return &cobra.Command{
		Use:   "migrate",
		Short: "Apply database migrations and exit",
		Long:  "Apply database migrations and exit. Of the configuration, only the sections db and log are needed.",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			settings, err := config.Load(*configFile, os.Environ())
			if err != nil {
				return err
			}
			if err := settings.DB.Validate(); err != nil {
				return err
			}
			logger, _, err := newLogger(settings.Log)
			if err != nil {
				return err
			}
			defer func() { _ = logger.Sync() }() // Standard error cannot be synced everywhere.
			return migrate(command.Context(), settings.DB, logger)
		},
	}
}

func migrate(ctx context.Context, settings config.DBConfig, logger *zap.Logger) error {
	store, err := db.Open(ctx, db.Options{URL: settings.URL, MaxConns: settings.MaxConns, ApplicationName: "nanaki-migrate"})
	if err != nil {
		return err
	}
	defer store.Close()
	if err := db.NewMigrator(store, logger.Named("db")).Apply(ctx); err != nil {
		return err
	}
	logger.Info("database is up to date")
	return nil
}
