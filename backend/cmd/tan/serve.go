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
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/settings"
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
		"frontend", cfg.HTTP.EnableFrontend,
		"api", cfg.HTTP.EnableAPI,
		"image_variant_worker", cfg.Worker.EnableImageVariantWorker,
		"worker_concurrency", cfg.Worker.ImageVariantConcurrency,
		"validation_worker", cfg.Worker.EnableValidationWorker,
		"validation_worker_concurrency", cfg.Worker.ValidationConcurrency,
		"tagger_worker", cfg.Worker.EnableTaggerWorker,
		"tagger_worker_concurrency", cfg.Worker.TaggerConcurrency,
		"import_worker", cfg.Worker.EnableImportWorker,
		"import_worker_concurrency", cfg.Worker.ImportConcurrency,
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

		if cfg.DB.AutoMigrate {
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

		settingsSvc, err := do.Invoke[*settings.Service](injector)
		if err != nil {
			return fmt.Errorf("init settings service: %w", err)
		}
		if _, err := settingsSvc.Reload(ctx); err != nil {
			return fmt.Errorf("load app settings: %w", err)
		}

		eventListener, err := do.Invoke[*events.Listener](injector)
		if err != nil {
			return fmt.Errorf("init event listener: %w", err)
		}
		settingsSvc.RegisterListener(eventListener)

		if cfg.HTTP.EnableAPI {
			eventHub, err := do.Invoke[*events.Hub](injector)
			if err != nil {
				return fmt.Errorf("init event hub: %w", err)
			}
			eventListener.Subscribe(events.ChannelImageEvents, eventHub.HandleImageEvent)
			eventListener.Subscribe(events.ChannelImportEvents, eventHub.HandleImportEvent)
		}

		jobRuntime, err := do.Invoke[*jobs.JobRuntime](injector)
		if err != nil {
			return fmt.Errorf("init job runtime: %w", err)
		}
		jobRuntime.RegisterListener(eventListener)

		if err := eventListener.Start(ctx); err != nil {
			return fmt.Errorf("start postgres event listener: %w", err)
		}
	}

	var storageBase string
	if cfg.NeedsStorage() {
		if _, err := do.Invoke[storage.Store](injector); err != nil {
			return fmt.Errorf("init storage: %w", err)
		}
		storageBase = cfg.Storage.Dir
	}

	if cfg.NeedsDB() {
		jobRuntime, err := do.Invoke[*jobs.JobRuntime](injector)
		if err != nil {
			return fmt.Errorf("init job runtime: %w", err)
		}
		if err := jobRuntime.Start(ctx); err != nil {
			return fmt.Errorf("start river worker: %w", err)
		}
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
		logger.Info("listening", "addr", cfg.HTTP.ListenAddr, "static_dir", cfg.HTTP.StaticDir, "storage_dir", storageBase)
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
