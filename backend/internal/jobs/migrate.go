package jobs

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// Migrate applies all pending RiverQueue schema migrations.
func Migrate(ctx context.Context, pool *pgxpool.Pool) (*rivermigrate.MigrateResult, error) {
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return nil, fmt.Errorf("init river migrator: %w", err)
	}
	res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return nil, fmt.Errorf("run river migrations: %w", err)
	}
	return res, nil
}

// ExistingMigrations returns River migrations currently applied in PostgreSQL.
func ExistingMigrations(ctx context.Context, pool *pgxpool.Pool) ([]rivermigrate.Migration, error) {
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return nil, fmt.Errorf("init river migrator: %w", err)
	}
	versions, err := migrator.ExistingVersions(ctx)
	if err != nil {
		return nil, fmt.Errorf("query river migrations: %w", err)
	}
	return versions, nil
}
