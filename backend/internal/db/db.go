package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db/migrations"
)

// Handle owns both the native pgxpool.Pool (used by River and pgx transactions)
// and a Bun *bun.DB backed by pgx/v5/stdlib in simple protocol mode.
type Handle struct {
	Bun   *bun.DB
	Pool  *pgxpool.Pool
	sqlDB *sql.DB
}

// Ping verifies connectivity on both the pgx pool and Bun database handle.
func (h *Handle) Ping(ctx context.Context) error {
	if h == nil || h.Pool == nil || h.Bun == nil {
		return errors.New("database handle is not initialized")
	}
	if err := h.Pool.Ping(ctx); err != nil {
		return err
	}
	return h.Bun.PingContext(ctx)
}

// Close releases all database connections held by Bun and pgxpool.
func (h *Handle) Close() error {
	if h == nil {
		return nil
	}
	var errs []error
	if h.Bun != nil {
		if err := h.Bun.Close(); err != nil {
			errs = append(errs, err)
		}
	} else if h.sqlDB != nil {
		if err := h.sqlDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if h.Pool != nil {
		h.Pool.Close()
	}
	return errors.Join(errs...)
}

// Open creates and configures both a native pgxpool.Pool and a Bun *bun.DB using pgx/v5.
func Open(ctx context.Context, cfg config.Config) (*Handle, error) {
	poolCfg, err := buildPoolConfig(cfg)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("open pgx pool: %w", err)
	}

	// Bun's multi-statement SQL migrations and query interpolation require SimpleProtocol,
	// whereas River requires pgxpool's default extended protocol.
	bunConnCfg := poolCfg.ConnConfig.Copy()
	bunConnCfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	sqlDB := stdlib.OpenDB(*bunConnCfg)
	sqlDB.SetMaxOpenConns(15)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	bunDB := bun.NewDB(sqlDB, pgdialect.New())
	return &Handle{
		Bun:   bunDB,
		Pool:  pool,
		sqlDB: sqlDB,
	}, nil
}

func buildPoolConfig(cfg config.Config) (*pgxpool.Config, error) {
	var poolCfg *pgxpool.Config
	var err error

	switch {
	case cfg.DatabaseURL != "":
		poolCfg, err = pgxpool.ParseConfig(cfg.DatabaseURL)
		if err != nil {
			return nil, fmt.Errorf("parse TAN_DATABASE_URL: %w", err)
		}
	case cfg.DatabaseSocket != "":
		poolCfg, err = pgxpool.ParseConfig("")
		if err != nil {
			return nil, fmt.Errorf("init pgx config: %w", err)
		}
		sockDir := filepath.Clean(cfg.DatabaseSocket)
		if strings.HasPrefix(filepath.Base(sockDir), ".s.PGSQL.") {
			sockDir = filepath.Dir(sockDir)
		}
		poolCfg.ConnConfig.Host = sockDir
		poolCfg.ConnConfig.Port = uint16(cfg.DatabasePort)
		poolCfg.ConnConfig.User = cfg.DatabaseUser
		poolCfg.ConnConfig.Database = cfg.DatabaseName
		poolCfg.ConnConfig.Fallbacks = nil
		poolCfg.ConnConfig.TLSConfig = nil
	default:
		return nil, errors.New("either TAN_DATABASE_URL or TAN_DATABASE_SOCKET must be set")
	}

	poolCfg.MaxConns = 15
	poolCfg.MinConns = 1
	poolCfg.MaxConnLifetime = 30 * time.Minute
	return poolCfg, nil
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
