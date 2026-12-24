package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/catalogfile"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
)

// defaultBackups is how many files "catalog export --directory" keeps.
const defaultBackups = 30

func newCatalogCommand(configFile *string) *cobra.Command {
	command := &cobra.Command{
		Use:   "catalog",
		Short: "Export and import the catalog, teams and administrators",
		Long: "Export and import the catalog, teams and administrators as YAML. Passwords and tokens are not included.\n" +
			"Of the configuration, only the sections db and log are needed.",
	}
	var file string
	var to destination
	export := &cobra.Command{
		Use:   "export",
		Short: "Write everything to a file",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			if to.keep < 1 {
				return errors.New("--keep must be at least 1")
			}
			return withStore(command.Context(), *configFile, func(ctx context.Context, _ config.Config, store *db.Store, _ *zap.Logger) error {
				return exportCatalog(ctx, store, to, command.OutOrStdout())
			})
		},
	}
	export.Flags().StringVar(&to.file, "file", "", "path of the file; standard output if empty")
	export.Flags().StringVar(&to.directory, "directory", "", "directory for backups: each export gets a file of its own, named after the time")
	export.Flags().IntVar(&to.keep, "keep", defaultBackups, "how many files stay in the directory")
	export.MarkFlagsMutuallyExclusive("file", "directory")

	load := &cobra.Command{
		Use:   "import",
		Short: "Add and change what a file contains, and delete nothing",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return withStore(command.Context(), *configFile, func(ctx context.Context, _ config.Config, store *db.Store, logger *zap.Logger) error {
				warnings, err := importCatalog(ctx, store, file, command.InOrStdin())
				if err != nil {
					return err
				}
				for _, warning := range warnings {
					logger.Warn("somebody should look at this", zap.String("detail", warning))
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

// destination is where an export goes: to a file, to a directory of backups, or to
// standard output.
type destination struct {
	file, directory string
	keep            int
}

func exportCatalog(ctx context.Context, store *db.Store, to destination, output io.Writer) error {
	file, err := catalogfile.Export(ctx, store)
	if err != nil {
		return err
	}
	switch {
	case to.directory != "":
		_, err := catalogfile.Backups{Directory: to.directory, Keep: to.keep}.Add(file, clock.System{}.Now())
		return err
	case to.file != "":
		return file.WriteTo(to.file)
	default:
		content, err := file.Encode()
		if err != nil {
			return err
		}
		_, err = output.Write(content)
		return err
	}
}

// importCatalog returns what somebody should look at although it was accepted.
func importCatalog(ctx context.Context, store *db.Store, path string, input io.Reader) (warnings []string, err error) {
	var content []byte
	if path == "-" {
		content, err = io.ReadAll(input)
	} else {
		content, err = os.ReadFile(path) //nolint:gosec // The administrator chooses the file.
	}
	if err != nil {
		return nil, fmt.Errorf("read the catalog file: %w", err)
	}
	file, err := catalogfile.Parse(content)
	if err != nil {
		return nil, err
	}
	by := audit.Source{Actor: audit.System, Origin: audit.Origin{UserAgent: "portal catalog import"}}
	return catalogfile.Import(ctx, store, by, file)
}
