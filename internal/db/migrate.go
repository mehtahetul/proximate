package db

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers the "pgx5://" database driver
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/mehtahetul/proximate/internal/db/migrations"
)

// RunMigrations applies every migration file newer than the version
// recorded in the schema_migrations table. On an empty database it runs
// all of them; on an up-to-date database it does nothing.
func RunMigrations() error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("load migration files: %w", err)
	}

	m, err := migrate.NewWithSourceInstance("iofs", src, databaseURL("pgx5"))
	if err != nil {
		return fmt.Errorf("initialise migrations: %w", err)
	}
	defer m.Close()

	// ErrNoChange just means "already up to date" — not a failure.
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}

	version, dirty, _ := m.Version()
	slog.Info("database schema ready", "version", version, "dirty", dirty)
	return nil
}
