package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/jobs"
)

// Package provides the HTTP rate limiter, Huma router, and HTTP server.
var Package = do.Package(
	do.Lazy(provideRateLimiter),
	do.Lazy(provideRouter),
	do.Lazy(provideHTTPServer),
)

func provideRateLimiter(_ do.Injector) (*RateLimiter, error) {
	// 15 burst attempts, replenishing 1 every 4 seconds per client IP.
	return NewRateLimiter(0.25, 15), nil
}

func provideRouter(i do.Injector) (*Router, error) {
	cfg := do.MustInvoke[config.Config](i)
	logger := do.MustInvoke[*slog.Logger](i)

	deps := RouterDeps{Logger: logger}
	if cfg.HTTP.EnableAPI {
		deps.AuthRateLimiter = do.MustInvoke[*RateLimiter](i)
		deps.AuthService = do.MustInvoke[AuthService](i)
		deps.Pinger = do.MustInvoke[Pinger](i)
		deps.ImageService = do.MustInvoke[ImageService](i)
		deps.LibraryService = do.MustInvoke[LibraryService](i)
		deps.TagService = do.MustInvoke[TagService](i)
		deps.AdminJobService = do.MustInvoke[jobs.AdminJobService](i)
		deps.SettingsService = do.MustInvoke[SettingsService](i)
		if importSvc, err := do.Invoke[ImportService](i); err == nil {
			deps.ImportService = importSvc
		}
		deps.EmbeddingStats = do.MustInvoke[EmbeddingStatsProvider](i)
		deps.EventHub = do.MustInvoke[*events.Hub](i)
	}
	return NewRouter(cfg, deps)
}

func provideHTTPServer(i do.Injector) (*http.Server, error) {
	cfg := do.MustInvoke[config.Config](i)
	router := do.MustInvoke[*Router](i)

	srv := &http.Server{
		Addr:              cfg.HTTP.ListenAddr,
		Handler:           router.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	if cfg.HTTP.EnableAPI {
		hub := do.MustInvoke[*events.Hub](i)
		// Close active SSE streams as soon as HTTP shutdown starts; otherwise
		// http.Server.Shutdown waits until its timeout before DI shuts down events.Hub.
		srv.RegisterOnShutdown(func() {
			_ = hub.Shutdown(context.Background())
		})
	}
	return srv, nil
}
