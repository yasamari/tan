package api

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/media"
)

// Pinger checks backend dependencies (such as PostgreSQL) for readiness.
type Pinger interface {
	Ping(ctx context.Context) error
}

// RouterOptions configures optional overrides for testing and customization.
type RouterOptions struct {
	AuthRateLimiter *RateLimiter
	Logger          *slog.Logger
	MediaService    *media.Service
	AdminJobService jobs.AdminService
}

// UserResponse represents the authenticated user payload returned to clients.
type UserResponse struct {
	ID        string    `json:"id" format:"uuid" doc:"User ID"`
	Username  string    `json:"username" doc:"Username"`
	Role      string    `json:"role" enum:"admin,user" doc:"User role"`
	CreatedAt time.Time `json:"created_at" doc:"Account creation timestamp"`
}

// SessionResponse represents session metadata returned to clients without secret tokens.
type SessionResponse struct {
	ID         string    `json:"id" format:"uuid" doc:"Session ID"`
	UserAgent  string    `json:"user_agent" doc:"User-Agent recorded when the session was created"`
	IPAddress  string    `json:"ip_address" doc:"Client IP recorded when the session was created"`
	CreatedAt  time.Time `json:"created_at" doc:"Session creation timestamp"`
	LastUsedAt time.Time `json:"last_used_at" doc:"Last activity timestamp"`
	ExpiresAt  time.Time `json:"expires_at" doc:"Session expiration timestamp"`
	Current    bool      `json:"current" doc:"Whether this session is the caller's current session"`
}

type HealthOutput struct {
	Body struct {
		Status string `json:"status" example:"ok" doc:"Service status"`
	}
}

type AuthConfigOutput struct {
	Body struct {
		RegistrationEnabled bool `json:"registration_enabled" doc:"Whether new user registration is currently enabled"`
		HasUsers            bool `json:"has_users" doc:"Whether at least one user exists"`
	}
}

type RegisterInput struct {
	Body struct {
		Username string `json:"username" minLength:"3" maxLength:"32" doc:"Desired username"`
		Password string `json:"password" minLength:"8" maxLength:"128" doc:"Account password"`
	}
}

type LoginInput struct {
	Body struct {
		Username string `json:"username" minLength:"1" maxLength:"64" doc:"Account username"`
		Password string `json:"password" minLength:"1" maxLength:"128" doc:"Account password"`
	}
}

type AuthSessionOutput struct {
	SetCookie string `header:"Set-Cookie" doc:"Session cookie header"`
	Body      struct {
		User    UserResponse    `json:"user"`
		Session SessionResponse `json:"session"`
	}
}

type MeOutput struct {
	Body struct {
		User    UserResponse    `json:"user"`
		Session SessionResponse `json:"session"`
	}
}

type LogoutOutput struct {
	SetCookie string `header:"Set-Cookie" doc:"Cleared session cookie header"`
}

type ChangePasswordInput struct {
	Body struct {
		CurrentPassword     string `json:"current_password" minLength:"1" maxLength:"128" doc:"Current password"`
		NewPassword         string `json:"new_password" minLength:"8" maxLength:"128" doc:"New password"`
		RevokeOtherSessions *bool  `json:"revoke_other_sessions,omitempty" doc:"Revoke all other active sessions (defaults to true)"`
	}
}

type ChangePasswordOutput struct {
	SetCookie string `header:"Set-Cookie" doc:"Rotated session cookie header"`
	Body      struct {
		Session         SessionResponse `json:"session"`
		RevokedSessions int64           `json:"revoked_sessions" doc:"Number of other sessions revoked"`
	}
}

type ListSessionsOutput struct {
	Body struct {
		Sessions []SessionResponse `json:"sessions"`
	}
}

type RevokeSessionInput struct {
	ID string `path:"id" format:"uuid" doc:"Target session ID"`
}

type RevokeSessionOutput struct {
	SetCookie string `header:"Set-Cookie" doc:"Cleared session cookie when revoking the current session"`
}

type RevokeOtherSessionsOutput struct {
	Body struct {
		RevokedCount int64 `json:"revoked_count" doc:"Number of other sessions revoked"`
	}
}

// NewRouter constructs the HTTP handler and Huma v2 API instance.
// authSvc and pinger may be nil when building the router strictly to export the OpenAPI schema.
func NewRouter(cfg config.Config, authSvc *auth.Service, pinger Pinger, opts ...RouterOptions) (http.Handler, huma.API, error) {
	var opt RouterOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	if opt.Logger == nil {
		opt.Logger = slog.Default()
	}
	if opt.AuthRateLimiter == nil {
		// 15 burst attempts, replenishing 1 every 4 seconds per client IP.
		opt.AuthRateLimiter = NewRateLimiter(0.25, 15)
	}

	mux := http.NewServeMux()
	var api huma.API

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

		api = humago.New(mux, humaCfg)

		public := huma.NewGroup(api, "/api/v1")
		authed := huma.NewGroup(api, "/api/v1")
		authed.UseSimpleModifier(func(op *huma.Operation) {
			op.Security = []map[string][]string{{"sessionCookie": {}}}
		})
		authed.UseMiddleware(RequireAuth(api, authSvc, cfg.CookieName))

		admin := huma.NewGroup(api, "/api/v1/admin")
		admin.UseSimpleModifier(func(op *huma.Operation) {
			op.Security = []map[string][]string{{"sessionCookie": {}}}
		})
		admin.UseMiddleware(RequireAuth(api, authSvc, cfg.CookieName))
		admin.UseMiddleware(RequireAdmin(api))

		registerPublicRoutes(cfg, public, authSvc, pinger)
		registerProtectedRoutes(cfg, authed, authSvc)
		registerMediaRoutes(cfg, authed, opt.MediaService)
		registerAdminRoutes(admin, opt.AdminJobService)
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
			return nil, nil, err
		}
	}

	rateLimitMiddleware := opt.AuthRateLimiter.Middleware(func(r *http.Request) bool {
		if r.Method != http.MethodPost {
			return false
		}
		return r.URL.Path == "/api/v1/auth/login" || r.URL.Path == "/api/v1/auth/register"
	})

	handler := withRecovery(opt.Logger)(
		withRequestLogging(opt.Logger)(
			withSecurityHeaders(
				WithRequestMeta(cfg.TrustProxy)(
					cop.Handler(
						rateLimitMiddleware(mux),
					),
				),
			),
		),
	)

	return handler, api, nil
}

func registerPublicRoutes(cfg config.Config, group *huma.Group, authSvc *auth.Service, pinger Pinger) {
	huma.Register(group, huma.Operation{
		OperationID: "getHealth",
		Method:      http.MethodGet,
		Path:        "/health",
		Summary:     "Health check",
		Description: "Checks server and PostgreSQL readiness.",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*HealthOutput, error) {
		if pinger != nil {
			pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			if err := pinger.Ping(pingCtx); err != nil {
				return nil, huma.Error503ServiceUnavailable("Database unavailable")
			}
		}
		out := &HealthOutput{}
		out.Body.Status = "ok"
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "getAuthConfig",
		Method:      http.MethodGet,
		Path:        "/auth/config",
		Summary:     "Authentication configuration",
		Description: "Returns public registration availability and initial setup status.",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*AuthConfigOutput, error) {
		if authSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Authentication service unavailable")
		}
		info, err := authSvc.GetConfig(ctx)
		if err != nil {
			return nil, mapAuthError(err)
		}
		out := &AuthConfigOutput{}
		out.Body.RegistrationEnabled = info.RegistrationEnabled
		out.Body.HasUsers = info.HasUsers
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "register",
		Method:        http.MethodPost,
		Path:          "/auth/register",
		Summary:       "Register user",
		Description:   "Creates a new account (the first user is granted admin role) and starts an HttpOnly session.",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *RegisterInput) (*AuthSessionOutput, error) {
		if authSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Authentication service unavailable")
		}
		meta := GetRequestMeta(ctx)
		res, err := authSvc.Register(ctx, auth.RegisterParams{
			Username:  input.Body.Username,
			Password:  input.Body.Password,
			UserAgent: meta.UserAgent,
			IPAddress: meta.IPAddress,
		})
		if err != nil {
			return nil, mapAuthError(err)
		}

		out := &AuthSessionOutput{}
		out.SetCookie = buildSessionCookie(cfg, res.RawToken, res.Session.ExpiresAt).String()
		out.Body.User = toUserResponse(res.User)
		out.Body.Session = toSessionResponse(res.Session, true)
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/auth/login",
		Summary:     "Log in",
		Description: "Authenticates with username and password and issues an HttpOnly session cookie.",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *LoginInput) (*AuthSessionOutput, error) {
		if authSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Authentication service unavailable")
		}
		meta := GetRequestMeta(ctx)
		res, err := authSvc.Login(ctx, auth.LoginParams{
			Username:  input.Body.Username,
			Password:  input.Body.Password,
			UserAgent: meta.UserAgent,
			IPAddress: meta.IPAddress,
		})
		if err != nil {
			return nil, mapAuthError(err)
		}

		out := &AuthSessionOutput{}
		out.SetCookie = buildSessionCookie(cfg, res.RawToken, res.Session.ExpiresAt).String()
		out.Body.User = toUserResponse(res.User)
		out.Body.Session = toSessionResponse(res.Session, true)
		return out, nil
	})
}

func registerProtectedRoutes(cfg config.Config, group *huma.Group, authSvc *auth.Service) {
	huma.Register(group, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/auth/logout",
		Summary:       "Log out",
		Description:   "Revokes the current session and clears the session cookie.",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, _ *struct{}) (*LogoutOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		if err := authSvc.Logout(ctx, authCtx.User.ID, authCtx.Session.ID); err != nil {
			return nil, mapAuthError(err)
		}
		out := &LogoutOutput{}
		out.SetCookie = clearSessionCookie(cfg).String()
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "getMe",
		Method:      http.MethodGet,
		Path:        "/auth/me",
		Summary:     "Get current user and session",
		Description: "Returns the authenticated user and current session metadata.",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		out := &MeOutput{}
		out.Body.User = toUserResponse(authCtx.User)
		out.Body.Session = toSessionResponse(authCtx.Session, true)
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "changePassword",
		Method:      http.MethodPut,
		Path:        "/auth/password",
		Summary:     "Change password",
		Description: "Verifies the current password, updates the password hash, rotates the current session token, and optionally revokes other sessions.",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *ChangePasswordInput) (*ChangePasswordOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		revokeOthers := true
		if input.Body.RevokeOtherSessions != nil {
			revokeOthers = *input.Body.RevokeOtherSessions
		}

		res, err := authSvc.ChangePassword(ctx, auth.ChangePasswordParams{
			UserID:              authCtx.User.ID,
			CurrentSessionID:    authCtx.Session.ID,
			CurrentPassword:     input.Body.CurrentPassword,
			NewPassword:         input.Body.NewPassword,
			RevokeOtherSessions: revokeOthers,
		})
		if err != nil {
			return nil, mapAuthError(err)
		}

		out := &ChangePasswordOutput{}
		out.SetCookie = buildSessionCookie(cfg, res.RawToken, res.Session.ExpiresAt).String()
		out.Body.Session = toSessionResponse(res.Session, true)
		out.Body.RevokedSessions = res.RevokedCount
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "listSessions",
		Method:      http.MethodGet,
		Path:        "/auth/sessions",
		Summary:     "List active sessions",
		Description: "Lists all non-expired sessions belonging to the authenticated user.",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, _ *struct{}) (*ListSessionsOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		sessions, err := authSvc.ListSessions(ctx, authCtx.User.ID, authCtx.Session.ID)
		if err != nil {
			return nil, mapAuthError(err)
		}

		items := make([]SessionResponse, 0, len(sessions))
		for _, s := range sessions {
			items = append(items, SessionResponse{
				ID:         s.ID.String(),
				UserAgent:  s.UserAgent,
				IPAddress:  s.IPAddress,
				CreatedAt:  s.CreatedAt,
				LastUsedAt: s.LastUsedAt,
				ExpiresAt:  s.ExpiresAt,
				Current:    s.Current,
			})
		}

		out := &ListSessionsOutput{}
		out.Body.Sessions = items
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "revokeSession",
		Method:        http.MethodDelete,
		Path:          "/auth/sessions/{id}",
		Summary:       "Revoke session",
		Description:   "Revokes a specific active session owned by the authenticated user.",
		Tags:          []string{"Sessions"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *RevokeSessionInput) (*RevokeSessionOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		targetID, err := uuid.Parse(input.ID)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(
				"Invalid session ID",
				&huma.ErrorDetail{Location: "path.id", Message: "Must be a valid UUID"},
			)
		}

		if err := authSvc.RevokeSession(ctx, authCtx.User.ID, targetID); err != nil {
			return nil, mapAuthError(err)
		}

		out := &RevokeSessionOutput{}
		if targetID == authCtx.Session.ID {
			out.SetCookie = clearSessionCookie(cfg).String()
		}
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "revokeOtherSessions",
		Method:      http.MethodDelete,
		Path:        "/auth/sessions",
		Summary:     "Revoke other sessions",
		Description: "Revokes all active sessions for the current user except the current session.",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, _ *struct{}) (*RevokeOtherSessionsOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		count, err := authSvc.RevokeOtherSessions(ctx, authCtx.User.ID, authCtx.Session.ID)
		if err != nil {
			return nil, mapAuthError(err)
		}
		out := &RevokeOtherSessionsOutput{}
		out.Body.RevokedCount = count
		return out, nil
	})
}

func toUserResponse(u *db.User) UserResponse {
	return UserResponse{
		ID:        u.ID.String(),
		Username:  u.Username,
		Role:      u.Role,
		CreatedAt: u.CreatedAt,
	}
}

func toSessionResponse(s *db.Session, current bool) SessionResponse {
	return SessionResponse{
		ID:         s.ID.String(),
		UserAgent:  s.UserAgent,
		IPAddress:  s.IPAddress,
		CreatedAt:  s.CreatedAt,
		LastUsedAt: s.LastUsedAt,
		ExpiresAt:  s.ExpiresAt,
		Current:    current,
	}
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(status int) {
	sr.status = status
	sr.ResponseWriter.WriteHeader(status)
}

func withRequestLogging(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			logger.Info(
				"http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
			)
		})
	}
}

func withRecovery(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.Error("panic recovered", "panic", rec, "stack", string(debug.Stack()))
					http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
