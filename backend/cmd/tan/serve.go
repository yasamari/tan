package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/app"
	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/storage"
)

func runServe(args []string, logger *slog.Logger) (retErr error) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger.Info(
		"starting tan",
		"frontend", cfg.EnableFrontend,
		"api", cfg.EnableAPI,
		"image_variant_worker", cfg.EnableImageVariantWorker,
		"worker_concurrency", cfg.ImageVariantWorkerConcurrency,
		"tagger_worker", cfg.EnableTaggerWorker,
		"tagger_worker_concurrency", cfg.TaggerWorkerConcurrency,
		"vector_index_worker", cfg.EnableVectorIndexWorker,
		"vector_index_maintenance_interval", cfg.VectorIndexMaintenanceInterval.String(),
	)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	injector := app.NewContainer(cfg, logger)
	defer func() {
		shutdownErr := app.Shutdown(injector, 30*time.Second)
		imaging.Shutdown()
		if shutdownErr != nil {
			retErr = errors.Join(retErr, shutdownErr)
		}
	}()

	if cfg.NeedsDB() {
		database, err := do.Invoke[*db.Handle](injector)
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}

		pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
		err = do.HealthCheckWithContext[*db.Handle](pingCtx, injector)
		pingCancel()
		if err != nil {
			return fmt.Errorf("ping database: %w", err)
		}

		if cfg.AutoMigrate {
			group, err := db.Migrate(ctx, database.Bun)
			if err != nil {
				return fmt.Errorf("auto-migrate: %w", err)
			}
			if !group.IsZero() {
				logger.Info("database migrations applied", "group", group.String())
			}

			riverRes, err := jobs.Migrate(ctx, database.Pool)
			if err != nil {
				return fmt.Errorf("auto-migrate river: %w", err)
			}
			if len(riverRes.Versions) > 0 {
				logger.Info("river migrations applied", "count", len(riverRes.Versions))
			}
		}
	}

	var storageBase string
	if cfg.NeedsStorage() {
		store, err := do.Invoke[storage.Store](injector)
		if err != nil {
			return fmt.Errorf("init local storage: %w", err)
		}
		storageBase = store.BaseDir()
	}

	if cfg.NeedsDB() {
		jobMgr, err := do.Invoke[*jobs.Manager](injector)
		if err != nil {
			return fmt.Errorf("init job manager: %w", err)
		}
		if cfg.HasWorkers() {
			if err := jobMgr.Start(ctx); err != nil {
				return fmt.Errorf("start river worker: %w", err)
			}
		}
	}

	if cfg.EnableAPI {
		cleaner, err := do.Invoke[*auth.SessionCleaner](injector)
		if err != nil {
			return fmt.Errorf("init session cleaner: %w", err)
		}
		cleaner.Start(ctx)
	}

	if !cfg.NeedsHTTP() {
		logger.Info("running in worker-only mode (HTTP server disabled)")
		<-ctx.Done()
		logger.Info("shutting down worker")
		return nil
	}

	srv, err := do.Invoke[*http.Server](injector)
	if err != nil {
		return fmt.Errorf("build http server: %w", err)
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.ListenAddr, "static_dir", cfg.StaticDir, "storage_dir", storageBase)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down server")
		return nil
	}
}
