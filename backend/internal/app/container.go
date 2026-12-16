package app

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"time"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/tagger"
)

// NewContainer creates the application root DI container with all production service packages.
func NewContainer(cfg config.Config, logger *slog.Logger) *do.RootScope {
	if logger == nil {
		logger = slog.Default()
	}

	return do.New(
		do.Eager(cfg),
		do.Eager(logger),
		imaging.Package,
		db.Package,
		storage.Package,
		tagger.Package,
		jobs.Package,
		do.Bind[*db.Handle, api.Pinger](),
		do.Bind[*jobs.Manager, media.VariantJobEnqueuer](),
		auth.Package,
		media.Package,
		do.Bind[*auth.Service, api.AuthService](),
		do.Bind[*media.Service, api.MediaService](),
		api.Package,
	)
}

// NewOpenAPIContainer creates a DI container configured to generate the OpenAPI schema without DB or storage.
func NewOpenAPIContainer(cfg config.Config, logger *slog.Logger) *do.RootScope {
	injector := NewContainer(cfg, logger)
	do.OverrideValue[api.AuthService](injector, nil)
	do.OverrideValue[api.Pinger](injector, nil)
	do.OverrideValue[api.MediaService](injector, nil)
	do.OverrideValue[jobs.AdminService](injector, nil)
	return injector
}

// Shutdown gracefully stops all instantiated services in reverse dependency order within timeout.
func Shutdown(injector *do.RootScope, timeout time.Duration) error {
	if injector == nil {
		return nil
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	report := injector.ShutdownWithContext(ctx)
	if report == nil || len(report.Errors) == 0 {
		return nil
	}

	keys := make([]do.ServiceDescription, 0, len(report.Errors))
	for svc := range report.Errors {
		keys = append(keys, svc)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].ScopeName != keys[j].ScopeName {
			return keys[i].ScopeName < keys[j].ScopeName
		}
		return keys[i].Service < keys[j].Service
	})

	var errs []error
	for _, k := range keys {
		if err := report.Errors[k]; err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
