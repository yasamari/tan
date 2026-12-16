package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/app"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/jobs"
)

func runMigrate(args []string, logger *slog.Logger) (retErr error) {
	action := "up"
	if len(args) > 0 {
		action = args[0]
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	injector := app.NewContainer(cfg, logger)
	defer func() {
		if shutdownErr := app.Shutdown(injector, 10*time.Second); shutdownErr != nil {
			retErr = errors.Join(retErr, shutdownErr)
		}
	}()

	database, err := do.Invoke[*db.Handle](injector)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	switch action {
	case "up":
		group, err := db.Migrate(ctx, database.Bun)
		if err != nil {
			return err
		}
		if group.IsZero() {
			logger.Info("database is up to date")
		} else {
			logger.Info("migrated", "group", group.String())
		}

		riverRes, err := jobs.Migrate(ctx, database.Pool)
		if err != nil {
			return err
		}
		if len(riverRes.Versions) == 0 {
			logger.Info("river schema is up to date")
		} else {
			logger.Info("river migrated", "count", len(riverRes.Versions))
		}
	case "down":
		group, err := db.Rollback(ctx, database.Bun)
		if err != nil {
			return err
		}
		if group.IsZero() {
			logger.Info("no migrations to roll back")
		} else {
			logger.Info("rolled back", "group", group.String())
		}
	case "status":
		slice, err := db.MigrationStatus(ctx, database.Bun)
		if err != nil {
			return err
		}
		riverVersions, err := jobs.ExistingMigrations(ctx, database.Pool)
		if err != nil {
			return err
		}
		var riverParts []string
		for _, v := range riverVersions {
			riverParts = append(riverParts, fmt.Sprintf("%d:%s", v.Version, v.Name))
		}
		fmt.Printf("applied: %s\nunapplied: %s\nriver_applied: %s\n", slice.Applied(), slice.Unapplied(), strings.Join(riverParts, ", "))
	default:
		return fmt.Errorf("unknown migrate action %q (expected: up, down, status)", action)
	}
	return nil
}
