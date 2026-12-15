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
	"syscall"
	"time"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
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

	bunDB, err := db.Open(cfg)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = bunDB.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
	err = bunDB.PingContext(pingCtx)
	pingCancel()
	if err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	if cfg.AutoMigrate {
		group, err := db.Migrate(ctx, bunDB)
		if err != nil {
			return fmt.Errorf("auto-migrate: %w", err)
		}
		if !group.IsZero() {
			logger.Info("database migrations applied", "group", group.String())
		}
	}

	hasher, err := auth.NewPasswordHasher()
	if err != nil {
		return fmt.Errorf("init password hasher: %w", err)
	}

	localStore, err := storage.NewLocalStorage(cfg.StorageDir)
	if err != nil {
		return fmt.Errorf("init local storage: %w", err)
	}

	imaging.Startup(logger)
	defer imaging.Shutdown()

	repo := db.NewAuthRepository(bunDB)
	authSvc := auth.NewService(repo, hasher, cfg.SessionTTL, cfg.AllowRegistration)
	imageRepo := db.NewImageRepository(bunDB)
	mediaSvc := media.NewService(imageRepo, localStore, cfg.MaxUploadBytes)

	handler, _, err := api.NewRouter(cfg, authSvc, repo, api.RouterOptions{
		Logger:       logger,
		MediaService: mediaSvc,
	})
	if err != nil {
		return fmt.Errorf("build router: %w", err)
	}

	go cleanupLoop(ctx, authSvc, logger)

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
		logger.Info("listening", "addr", cfg.ListenAddr, "static_dir", cfg.StaticDir, "storage_dir", localStore.BaseDir())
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
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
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
	bunDB, err := db.Open(cfg)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = bunDB.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	switch action {
	case "up":
		group, err := db.Migrate(ctx, bunDB)
		if err != nil {
			return err
		}
		if group.IsZero() {
			logger.Info("database is up to date")
		} else {
			logger.Info("migrated", "group", group.String())
		}
	case "down":
		group, err := db.Rollback(ctx, bunDB)
		if err != nil {
			return err
		}
		if group.IsZero() {
			logger.Info("no migrations to roll back")
		} else {
			logger.Info("rolled back", "group", group.String())
		}
	case "status":
		slice, err := db.MigrationStatus(ctx, bunDB)
		if err != nil {
			return err
		}
		fmt.Printf("applied: %s\nunapplied: %s\n", slice.Applied(), slice.Unapplied())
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
