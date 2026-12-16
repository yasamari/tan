package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/storage"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}

	var err error
	switch cmd {
	case "serve":
		err = runServe(args, logger)
	case "migrate":
		err = runMigrate(args, logger)
	case "openapi":
		err = runOpenAPI(args)
	default:
		err = fmt.Errorf("unknown subcommand %q (expected: serve, migrate, openapi)", cmd)
	}

	if err != nil {
		logger.Error("command failed", "command", cmd, "error", err)
		os.Exit(1)
	}
}

func runServe(args []string, logger *slog.Logger) error {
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
	)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var (
		database   *db.Handle
		localStore *storage.LocalStorage
		imageRepo  *db.BunImageRepository
		jobMgr     *jobs.Manager
		authSvc    *auth.Service
		mediaSvc   *media.Service
	)

	if cfg.NeedsDB() {
		database, err = db.Open(ctx, cfg)
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer func() {
			if closeErr := database.Close(); closeErr != nil {
				logger.Warn("database close error", "error", closeErr)
			}
		}()

		pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
		err = database.Ping(pingCtx)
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

	if cfg.NeedsStorage() {
		localStore, err = storage.NewLocalStorage(cfg.StorageDir)
		if err != nil {
			return fmt.Errorf("init local storage: %w", err)
		}
	}

	if cfg.NeedsVips() {
		imaging.Startup(logger)
		defer imaging.Shutdown()
	}

	if cfg.NeedsDB() {
		imageRepo = db.NewImageRepository(database.Bun, database.Pool)
		jobMgr, err = jobs.NewManager(cfg, database.Pool, imageRepo, localStore, logger)
		if err != nil {
			return fmt.Errorf("init job manager: %w", err)
		}
		if cfg.EnableImageVariantWorker {
			if err := jobMgr.Start(ctx); err != nil {
				return fmt.Errorf("start river worker: %w", err)
			}
		}
	}

	if cfg.EnableAPI {
		hasher, err := auth.NewPasswordHasher()
		if err != nil {
			return fmt.Errorf("init password hasher: %w", err)
		}
		authRepo := db.NewAuthRepository(database.Bun)
		authSvc = auth.NewService(authRepo, hasher, cfg.SessionTTL, cfg.AllowRegistration)
		var enqueuer media.VariantJobEnqueuer
		if jobMgr != nil {
			enqueuer = jobMgr
		}
		mediaSvc = media.NewService(imageRepo, localStore, cfg.MaxUploadBytes, enqueuer)
		go cleanupLoop(ctx, authSvc, logger)
	}

	if !cfg.NeedsHTTP() {
		logger.Info("running in worker-only mode (HTTP server disabled)")
		<-ctx.Done()
		logger.Info("shutting down worker")
		return stopJobManager(jobMgr)
	}

	var pinger api.Pinger
	if database != nil {
		pinger = database
	}
	var adminSvc jobs.AdminService
	if jobMgr != nil {
		adminSvc = jobMgr
	}

	handler, _, err := api.NewRouter(cfg, authSvc, pinger, api.RouterOptions{
		Logger:          logger,
		MediaService:    mediaSvc,
		AdminJobService: adminSvc,
	})
	if err != nil {
		return fmt.Errorf("build router: %w", err)
	}

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		storageBase := ""
		if localStore != nil {
			storageBase = localStore.BaseDir()
		}
		logger.Info("listening", "addr", cfg.ListenAddr, "static_dir", cfg.StaticDir, "storage_dir", storageBase)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return errors.Join(err, stopJobManager(jobMgr))
	case <-ctx.Done():
		logger.Info("shutting down server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		httpErr := srv.Shutdown(shutdownCtx)
		cancel()

		workerErr := stopJobManager(jobMgr)
		return errors.Join(httpErr, workerErr)
	}
}

func stopJobManager(jobMgr *jobs.Manager) error {
	if jobMgr == nil {
		return nil
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return jobMgr.Stop(stopCtx)
}

func cleanupLoop(ctx context.Context, authSvc *auth.Service, logger *slog.Logger) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			deleted, err := authSvc.CleanupExpiredSessions(cleanCtx)
			cancel()
			if err != nil {
				logger.Warn("expired session cleanup failed", "error", err)
			} else if deleted > 0 {
				logger.Info("cleaned up expired sessions", "count", deleted)
			}
		}
	}
}

func runMigrate(args []string, logger *slog.Logger) error {
	action := "up"
	if len(args) > 0 {
		action = args[0]
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	database, err := db.Open(context.Background(), cfg)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = database.Close() }()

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

func runOpenAPI(args []string) error {
	fs := flag.NewFlagSet("openapi", flag.ContinueOnError)
	outputPath := fs.String("o", "", "output file path (writes to stdout if empty)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg := config.Config{
		ListenAddr:     "127.0.0.1:8080",
		CookieName:     "tan_session",
		SessionTTL:     720 * time.Hour,
		StorageDir:     "./.data/storage",
		MaxUploadBytes: 50 * 1024 * 1024,
		EnableAPI:      true,
	}
	_, humaAPI, err := api.NewRouter(cfg, nil, nil)
	if err != nil {
		return fmt.Errorf("build router for openapi: %w", err)
	}

	specBytes, err := humaAPI.OpenAPI().DowngradeYAML()
	if err != nil {
		return fmt.Errorf("downgrade openapi yaml: %w", err)
	}

	if *outputPath == "" {
		_, err = os.Stdout.Write(specBytes)
		return err
	}

	if err := os.MkdirAll(filepath.Dir(*outputPath), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(*outputPath, specBytes, 0o644); err != nil {
		return fmt.Errorf("write openapi file: %w", err)
	}
	return nil
}
