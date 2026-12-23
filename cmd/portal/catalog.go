package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/catalogfile"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
)

func newCatalogCommand(configFile *string) *cobra.Command {
	command := &cobra.Command{
		Use:   "catalog",
		Short: "Export and import the catalog, teams and administrators",
		Long: "Export and import the catalog, teams and administrators as YAML. Passwords and tokens are not included.\n" +
			"Of the configuration, only the sections db and log are needed.",
	}
	var file string
	export := &cobra.Command{
		Use:   "export",
		Short: "Write everything to a file",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return withStore(command.Context(), *configFile, func(ctx context.Context, _ config.Config, store *db.Store, _ *zap.Logger) error {
				return exportCatalog(ctx, store, file, command.OutOrStdout())
			})
		},
	}
	export.Flags().StringVar(&file, "file", "", "path of the file; standard output if empty")

	load := &cobra.Command{
		Use:   "import",
		Short: "Add and change what a file contains, and delete nothing",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return withStore(command.Context(), *configFile, func(ctx context.Context, _ config.Config, store *db.Store, logger *zap.Logger) error {
				if err := importCatalog(ctx, store, file, command.InOrStdin()); err != nil {
					return err
				}
				logger.Info("catalog imported")
				return nil
			})
		},
	}
	load.Flags().StringVar(&file, "file", "", "path of the file; - for standard input")
	_ = load.MarkFlagRequired("file") // Fails only if there is no such flag.
	command.AddCommand(export, load)
	return command
}

// withStore runs a command that needs a database whose schema is up to date.
func withStore(
	ctx context.Context, configFile string, run func(ctx context.Context, settings config.Config, store *db.Store, logger *zap.Logger) error,
) error {
	settings, err := config.Load(configFile, os.Environ())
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
	store, err := db.Open(ctx, db.Options{URL: settings.DB.URL, MaxConns: settings.DB.MaxConns, ApplicationName: "nanaki-command"})
	if err != nil {
		return err
	}
	defer store.Close()
	settings.DB.AutoMigrate = false // A command that only reads should not change the schema.
	if err := prepareSchema(ctx, settings.DB, store, logger); err != nil {
		return err
	}
	return run(ctx, settings, store, logger)
}

// exportCatalog writes to path, or to output if it is empty. An existing file is
// replaced only once the new one is complete.
func exportCatalog(ctx context.Context, store *db.Store, path string, output io.Writer) error {
	file, err := catalogfile.Export(ctx, store)
	if err != nil {
		return err
	}
	content, err := file.Encode()
	if err != nil {
		return err
	}
	if path == "" {
		_, err := output.Write(content)
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temporary.Name()) }() // Does nothing after the renaming.
	_, err = temporary.Write(content)
	if err := errors.Join(err, temporary.Sync(), temporary.Close()); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}

func importCatalog(ctx context.Context, store *db.Store, path string, input io.Reader) error {
	var content []byte
	var err error
	if path == "-" {
		content, err = io.ReadAll(input)
	} else {
		content, err = os.ReadFile(path) //nolint:gosec // The administrator chooses the file.
	}
	if err != nil {
		return fmt.Errorf("read the catalog file: %w", err)
	}
	file, err := catalogfile.Parse(content)
	if err != nil {
		return err
	}
	by := audit.Source{Actor: audit.System, Origin: audit.Origin{UserAgent: "portal catalog import"}}
	return catalogfile.Import(ctx, store, by, file)
}
