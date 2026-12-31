package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/yasamari/tan/backend/internal/config"
)

// Router bundles the HTTP handler chain and underlying Huma v2 API instance.
type Router struct {
	Handler http.Handler
	API     huma.API
}

// NewRouter constructs the HTTP handler and Huma v2 API instance.
func NewRouter(cfg config.Config, deps RouterDeps) (*Router, error) {
	if deps.Logger == nil {
		return nil, errors.New("logger must not be nil")
	}
	if cfg.HTTP.EnableAPI {
		if deps.AuthRateLimiter == nil {
			return nil, errors.New("auth rate limiter must not be nil")
		}
		if deps.AuthService == nil {
			return nil, errors.New("auth service must not be nil")
		}
		if deps.Pinger == nil {
			return nil, errors.New("pinger must not be nil")
		}
		if deps.ImageService == nil {
			return nil, errors.New("image service must not be nil")
		}
		if deps.LibraryService == nil {
			return nil, errors.New("library service must not be nil")
		}
		if deps.TagService == nil {
			return nil, errors.New("tag service must not be nil")
		}
		if deps.AdminJobService == nil {
			return nil, errors.New("admin job service must not be nil")
		}
		if deps.SettingsService == nil {
			return nil, errors.New("settings service must not be nil")
		}
		if deps.EmbeddingStats == nil {
			return nil, errors.New("embedding stats provider must not be nil")
		}
	}
	return buildRouter(cfg, deps)
}

// NewSchemaRouter constructs a router strictly to export the OpenAPI schema without runtime services.
func NewSchemaRouter(cfg config.Config) (*Router, error) {
	cfg.HTTP.EnableAPI = true
	return buildRouter(cfg, RouterDeps{Logger: slog.Default()})
}

func buildRouter(cfg config.Config, deps RouterDeps) (*Router, error) {
	mux := http.NewServeMux()
	var humaAPI huma.API

	if cfg.HTTP.EnableAPI {
		humaCfg := huma.DefaultConfig("tan API", "0.1.0")
		humaCfg.Info.Description = "Self-hosted anime image library API"
		humaCfg.OpenAPIPath = "/api/openapi"
		humaCfg.DocsPath = "/api/docs"
		humaCfg.SchemasPath = "/api/schemas"
		humaCfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
			"sessionCookie": {
				Type: "apiKey",
				In:   "cookie",
				Name: cfg.Auth.CookieName,
			},
		}

		humaAPI = humago.New(mux, humaCfg)

		public := huma.NewGroup(humaAPI, "/api/v1")
		authed := huma.NewGroup(humaAPI, "/api/v1")
		authed.UseSimpleModifier(func(op *huma.Operation) {
			op.Security = []map[string][]string{{"sessionCookie": {}}}
		})
		authed.UseMiddleware(RequireAuth(humaAPI, deps.AuthService, cfg.Auth.CookieName, deps.Logger))

		admin := huma.NewGroup(humaAPI, "/api/v1/admin")
		admin.UseSimpleModifier(func(op *huma.Operation) {
			op.Security = []map[string][]string{{"sessionCookie": {}}}
		})
		admin.UseMiddleware(RequireAuth(humaAPI, deps.AuthService, cfg.Auth.CookieName, deps.Logger))

		registerHealthRoutes(public, deps.Pinger)
		registerPublicAuthRoutes(cfg, public, deps.AuthService)
		registerProtectedAuthRoutes(cfg, authed)
		registerMediaRoutes(authed, deps.ImageService, deps.Logger)
		registerImageRoutes(authed, deps.ImageService, deps.LibraryService, deps.TagService, deps.Logger)
		registerBatchRoutes(authed, deps.ImageService, deps.TagService, deps.Logger)
		registerSavedSearchRoutes(authed, deps.LibraryService, deps.Logger)
		registerTrashRoutes(authed, deps.ImageService, deps.LibraryService, deps.Logger)
		registerTagRoutes(authed, deps.TagService, deps.Logger)
		registerImportRoutes(authed, admin, deps.ImportService, deps.Logger)
		registerAdminRoutes(admin, deps.AdminJobService, deps.Logger)
		registerAdminSettingsRoutes(admin, deps.SettingsService, deps.ImportService, deps.EmbeddingStats, deps.Logger)

		if deps.EventHub != nil {
			mux.Handle("/api/v1/events", newEventsHandler(deps.AuthService, cfg.Auth.CookieName, deps.EventHub, deps.Logger))
		}
	}

	if cfg.HTTP.EnableFrontend && cfg.HTTP.StaticDir != "" {
		mux.Handle("/", newSPAHandler(cfg.HTTP.StaticDir))
	} else {
		mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
			writeProblemNotFound(w)
		})
	}

	cop := http.NewCrossOriginProtection()
	for _, origin := range cfg.HTTP.TrustedOrigins {
		if err := cop.AddTrustedOrigin(origin); err != nil {
			return nil, err
		}
	}

	rateLimitMiddleware := deps.AuthRateLimiter.Middleware(func(r *http.Request) bool {
		return r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login"
	})

	var uploadLimitMiddleware func(http.Handler) http.Handler
	if deps.SettingsService != nil {
		uploadLimitMiddleware = func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == "/api/v1/images" {
					if maxBytes := deps.SettingsService.MaxUploadBytes(); maxBytes > 0 {
						r.Body = http.MaxBytesReader(w, r.Body, maxBytes+1<<20)
					}
				}
				next.ServeHTTP(w, r)
			})
		}
	} else {
		uploadLimitMiddleware = func(next http.Handler) http.Handler { return next }
	}

	handler := withRecovery(deps.Logger)(
		withRequestLogging(deps.Logger)(
			withSecurityHeaders(
				WithRequestMeta(cfg.HTTP.TrustProxy)(
					cop.Handler(
						rateLimitMiddleware(
							uploadLimitMiddleware(mux),
						),
					),
				),
			),
		),
	)

	return &Router{
		Handler: handler,
		API:     humaAPI,
	}, nil
}
