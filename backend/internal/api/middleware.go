package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/db"
)

type contextKey int

const (
	authSessionContextKey contextKey = iota + 1
	requestMetaContextKey
)

// RequestMeta holds client network metadata extracted before Huma routing.
type RequestMeta struct {
	IPAddress string
	UserAgent string
}

// WithRequestMeta injects sanitized client IP and User-Agent into the request context.
func WithRequestMeta(trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			meta := RequestMeta{
				IPAddress: extractClientIP(r, trustProxy),
				UserAgent: r.UserAgent(),
			}
			ctx := context.WithValue(r.Context(), requestMetaContextKey, meta)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// GetRequestMeta returns RequestMeta stored in ctx, or an empty struct if absent.
func GetRequestMeta(ctx context.Context) RequestMeta {
	meta, _ := ctx.Value(requestMetaContextKey).(RequestMeta)
	return meta
}

// RequireAuth validates the session cookie and injects the authenticated session into ctx.
func RequireAuth(api huma.API, authSvc AuthService, cookieName string, logger *slog.Logger) func(huma.Context, func(huma.Context)) {
	if logger == nil {
		logger = slog.Default()
	}
	return func(ctx huma.Context, next func(huma.Context)) {
		if authSvc == nil {
			_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "Authentication service unavailable")
			return
		}

		cookie, err := huma.ReadCookie(ctx, cookieName)
		if err != nil || cookie.Value == "" {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required")
			return
		}
		rawToken := cookie.Value

		authenticated, err := authSvc.Authenticate(ctx.Context(), rawToken)
		if err != nil {
			if errors.Is(err, auth.ErrUnauthorized) {
				_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required")
				return
			}
			logger.Error("failed to verify session", "error", err)
			_ = huma.WriteErr(api, ctx, http.StatusInternalServerError, "Failed to verify session")
			return
		}

		next(huma.WithValue(ctx, authSessionContextKey, authenticated))
	}
}

// GetAuthenticatedSession retrieves the authenticated session placed by RequireAuth.
func GetAuthenticatedSession(ctx context.Context) (*auth.AuthenticatedSession, bool) {
	sess, ok := ctx.Value(authSessionContextKey).(*auth.AuthenticatedSession)
	return sess, ok && sess != nil
}

// RequireAdmin verifies that the authenticated user has the admin role.
func RequireAdmin(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		authCtx, ok := GetAuthenticatedSession(ctx.Context())
		if !ok {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required")
			return
		}
		if authCtx.User.Role != db.RoleAdmin {
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "Administrator privileges required")
			return
		}
		next(ctx)
	}
}

func extractClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if first, _, _ := strings.Cut(xff, ","); strings.TrimSpace(first) != "" {
				if ip := net.ParseIP(strings.TrimSpace(first)); ip != nil {
					return ip.String()
				}
			}
		}
		if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
			if ip := net.ParseIP(xrip); ip != nil {
				return ip.String()
			}
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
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
