package api

import (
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
// Service fields in deps may be nil when building the router strictly to export the OpenAPI schema.
func NewRouter(cfg config.Config, deps RouterDeps) (*Router, error) {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.AuthRateLimiter == nil {
		// 15 burst attempts, replenishing 1 every 4 seconds per client IP.
		deps.AuthRateLimiter = NewRateLimiter(0.25, 15)
	}

	mux := http.NewServeMux()
	var humaAPI huma.API

	if cfg.EnableAPI {
		humaCfg := huma.DefaultConfig("tan API", "0.1.0")
		humaCfg.Info.Description = "Self-hosted anime image library API"
		humaCfg.OpenAPIPath = "/api/openapi"
		humaCfg.DocsPath = "/api/docs"
		humaCfg.SchemasPath = "/api/schemas"
		humaCfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
			"sessionCookie": {
				Type: "apiKey",
				In:   "cookie",
				Name: cfg.CookieName,
			},
		}

		humaAPI = humago.New(mux, humaCfg)

		public := huma.NewGroup(humaAPI, "/api/v1")
		authed := huma.NewGroup(humaAPI, "/api/v1")
		authed.UseSimpleModifier(func(op *huma.Operation) {
			op.Security = []map[string][]string{{"sessionCookie": {}}}
		})
		authed.UseMiddleware(RequireAuth(humaAPI, deps.AuthService, cfg.CookieName, deps.Logger))

		admin := huma.NewGroup(humaAPI, "/api/v1/admin")
		admin.UseSimpleModifier(func(op *huma.Operation) {
			op.Security = []map[string][]string{{"sessionCookie": {}}}
		})
		admin.UseMiddleware(RequireAuth(humaAPI, deps.AuthService, cfg.CookieName, deps.Logger))
		admin.UseMiddleware(RequireAdmin(humaAPI))

		registerHealthRoutes(public, deps.Pinger)
		registerPublicAuthRoutes(cfg, public, deps.AuthService)
		registerProtectedAuthRoutes(cfg, authed, deps.AuthService)
		registerSessionRoutes(cfg, authed, deps.AuthService)
		registerMediaRoutes(cfg, authed, deps.MediaService, deps.Logger)
		registerImageRoutes(authed, deps.MediaService, deps.Logger)
		registerTagRoutes(authed, deps.MediaService, deps.Logger)
		registerAdminRoutes(admin, deps.AdminJobService, deps.Logger)
	}

	if cfg.EnableFrontend && cfg.StaticDir != "" {
		mux.Handle("/", newSPAHandler(cfg.StaticDir))
	} else {
		mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
			writeProblemNotFound(w)
		})
	}

	cop := http.NewCrossOriginProtection()
	for _, origin := range cfg.TrustedOrigins {
		if err := cop.AddTrustedOrigin(origin); err != nil {
			return nil, err
		}
	}

	rateLimitMiddleware := deps.AuthRateLimiter.Middleware(func(r *http.Request) bool {
		if r.Method != http.MethodPost {
			return false
		}
		return r.URL.Path == "/api/v1/auth/login" || r.URL.Path == "/api/v1/auth/register"
	})

	handler := withRecovery(deps.Logger)(
		withRequestLogging(deps.Logger)(
			withSecurityHeaders(
				WithRequestMeta(cfg.TrustProxy)(
					cop.Handler(
						rateLimitMiddleware(mux),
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
