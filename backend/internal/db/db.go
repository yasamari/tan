package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/driver/pgdriver"
	"github.com/uptrace/bun/migrate"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db/migrations"
)

// Open creates and configures a Bun PostgreSQL database handle.
func Open(cfg config.Config) (*bun.DB, error) {
	var connector *pgdriver.Connector

	switch {
	case cfg.DatabaseURL != "":
		connector = pgdriver.NewConnector(pgdriver.WithDSN(cfg.DatabaseURL))
	case cfg.DatabaseSocket != "":
		sockAddr := cfg.DatabaseSocket
		if !strings.Contains(filepath.Base(sockAddr), ".s.PGSQL.") {
			sockAddr = filepath.Join(sockAddr, fmt.Sprintf(".s.PGSQL.%d", cfg.DatabasePort))
		}
		connector = pgdriver.NewConnector(
			pgdriver.WithNetwork("unix"),
			pgdriver.WithAddr(sockAddr),
			pgdriver.WithUser(cfg.DatabaseUser),
			pgdriver.WithDatabase(cfg.DatabaseName),
			pgdriver.WithInsecure(true),
		)
	default:
		return nil, errors.New("either TAN_DATABASE_URL or TAN_DATABASE_SOCKET must be set")
	}

	sqldb := sql.OpenDB(connector)
	sqldb.SetMaxOpenConns(25)
	sqldb.SetMaxIdleConns(5)
	sqldb.SetConnMaxLifetime(30 * time.Minute)

	db := bun.NewDB(sqldb, pgdialect.New())
	return db, nil
}

// Migrate initializes the migration table, acquires a lock, and runs pending migrations.
func Migrate(ctx context.Context, db *bun.DB) (*migrate.MigrationGroup, error) {
	migrator, err := newMigrator(db)
	if err != nil {
		return nil, err
	}
	if err := migrator.Init(ctx); err != nil {
		return nil, fmt.Errorf("init migrator: %w", err)
	}
	if err := migrator.Lock(ctx); err != nil {
		return nil, fmt.Errorf("lock migrations: %w", err)
	}
	defer func() { _ = migrator.Unlock(ctx) }()

	group, err := migrator.Migrate(ctx)
	if err != nil {
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	return group, nil
}

// Rollback rolls back the latest applied migration group.
func Rollback(ctx context.Context, db *bun.DB) (*migrate.MigrationGroup, error) {
	migrator, err := newMigrator(db)
	if err != nil {
		return nil, err
	}
	if err := migrator.Init(ctx); err != nil {
		return nil, fmt.Errorf("init migrator: %w", err)
	}
	if err := migrator.Lock(ctx); err != nil {
		return nil, fmt.Errorf("lock migrations: %w", err)
	}
	defer func() { _ = migrator.Unlock(ctx) }()

	group, err := migrator.Rollback(ctx)
	if err != nil {
		return nil, fmt.Errorf("rollback migrations: %w", err)
	}
	return group, nil
}

// MigrationStatus returns applied and unapplied migrations.
func MigrationStatus(ctx context.Context, db *bun.DB) (migrate.MigrationSlice, error) {
	migrator, err := newMigrator(db)
	if err != nil {
		return nil, err
	}
	if err := migrator.Init(ctx); err != nil {
		return nil, fmt.Errorf("init migrator: %w", err)
	}
	return migrator.MigrationsWithStatus(ctx)
}

func newMigrator(db *bun.DB) (*migrate.Migrator, error) {
	m, err := migrations.New()
	if err != nil {
		return nil, fmt.Errorf("discover migrations: %w", err)
	}
	return migrate.NewMigrator(db, m), nil
}
