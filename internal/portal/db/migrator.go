package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"go.uber.org/zap"
)

// migrationLock keeps replicas that start together from migrating at the same time.
const migrationLock = "migrate"

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrator brings the schema up to date.
type Migrator struct {
	store  *Store
	logger *zap.Logger
}

// NewMigrator returns a Migrator for the database of store.
func NewMigrator(store *Store, logger *zap.Logger) *Migrator {
	return &Migrator{store: store, logger: logger}
}

// Apply runs the migrations the database does not have yet. If another replica is
// doing so, it waits.
func (m *Migrator) Apply(ctx context.Context) (err error) {
	unlock, err := NewLocker(m.store).Lock(ctx, migrationLock)
	if err != nil {
		return fmt.Errorf("migrate the database: %w", err)
	}
	defer func() {
		if unlockErr := unlock(); unlockErr != nil {
			m.logger.Warn("migration lock not released cleanly", zap.Error(unlockErr))
		}
	}()
	return m.withProvider(func(provider *goose.Provider) error {
		applied, err := provider.Up(ctx)
		for _, migration := range applied {
			m.logger.Info("migration applied",
				zap.Int64("schema_version", migration.Source.Version), zap.Duration("duration_seconds", migration.Duration))
		}
		if err != nil {
			return fmt.Errorf("migrate the database: %w", err)
		}
		return nil
	})
}

// Pending reports whether there are migrations the database does not have. Migrations
// of a newer Portal, which runs beside this one during an upgrade, do not count.
func (m *Migrator) Pending(ctx context.Context) (pending bool, err error) {
	err = m.withProvider(func(provider *goose.Provider) error {
		pending, err = provider.HasPending(ctx)
		if err != nil {
			return fmt.Errorf("read the schema version: %w", err)
		}
		return nil
	})
	return pending, err
}

// withProvider lends goose, which is written for database/sql, connections of the
// pool.
func (m *Migrator) withProvider(use func(*goose.Provider) error) (err error) {
	files, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, stdlib.OpenDBFromPool(m.store.pool), files)
	if err != nil {
		return fmt.Errorf("read the migrations: %w", err)
	}
	defer func() { err = errors.Join(err, provider.Close()) }() // Leaves the pool open.
	return use(provider)
}
