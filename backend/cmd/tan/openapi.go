package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/config"
)

func runOpenAPI(args []string, logger *slog.Logger) error {
	fs := flag.NewFlagSet("openapi", flag.ContinueOnError)
	outputPath := fs.String("o", "", "output file path (writes to stdout if empty)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg := config.Config{
		HTTP: config.HTTPConfig{
			ListenAddr: "127.0.0.1:8080",
			EnableAPI:  true,
		},
		Storage: config.StorageConfig{
			Dir:            "./.data/storage",
			MaxUploadBytes: 50 * 1024 * 1024,
		},
		Auth: config.AuthConfig{
			CookieName:   "tan_session",
			CookieSecure: true,
			SessionTTL:   720 * time.Hour,
		},
	}

	router, err := api.NewSchemaRouter(cfg)
	if err != nil {
		return fmt.Errorf("build router for openapi: %w", err)
	}
	if router.API == nil {
		return fmt.Errorf("openapi router has no API instance")
	}

	specBytes, err := router.API.OpenAPI().DowngradeYAML()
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
