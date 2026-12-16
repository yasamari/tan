package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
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
func RequireAuth(api huma.API, authSvc *auth.Service, cookieName string) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if authSvc == nil {
			_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "Authentication service unavailable")
			return
		}

		rawToken := readCookie(ctx.Header("Cookie"), cookieName)
		if rawToken == "" {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required")
			return
		}

		authenticated, err := authSvc.Authenticate(ctx.Context(), rawToken)
		if err != nil {
			if errors.Is(err, auth.ErrUnauthorized) {
				_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required")
				return
			}
			slog.Error("failed to verify session", "error", err)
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

func readCookie(rawHeader, name string) string {
	if rawHeader == "" {
		return ""
	}
	req := &http.Request{Header: http.Header{"Cookie": {rawHeader}}}
	cookie, err := req.Cookie(name)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func buildSessionCookie(cfg config.Config, rawToken string, expiresAt time.Time) *http.Cookie {
	maxAge := max(int(time.Until(expiresAt).Seconds()), 0)
	return &http.Cookie{
		Name:     cfg.CookieName,
		Value:    rawToken,
		Path:     "/",
		Expires:  expiresAt.UTC(),
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	}
}

func clearSessionCookie(cfg config.Config) *http.Cookie {
	return &http.Cookie{
		Name:     cfg.CookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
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

func mapAuthError(err error) error {
	var valErr *auth.ValidationError
	if errors.As(err, &valErr) {
		details := make([]error, 0, len(valErr.Fields))
		for _, f := range valErr.Fields {
			details = append(details, &huma.ErrorDetail{
				Location: "body." + f.Field,
				Message:  f.Message,
			})
		}
		return huma.Error422UnprocessableEntity("Validation failed", details...)
	}

	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		return huma.Error401Unauthorized("Invalid username or password")
	case errors.Is(err, auth.ErrInvalidCurrentPassword):
		return huma.Error422UnprocessableEntity(
			"Current password is incorrect",
			&huma.ErrorDetail{
				Location: "body.current_password",
				Message:  "Current password is incorrect",
			},
		)
	case errors.Is(err, auth.ErrUsernameTaken):
		return huma.Error409Conflict(
			"Username is already taken",
			&huma.ErrorDetail{
				Location: "body.username",
				Message:  "Username is already taken",
			},
		)
	case errors.Is(err, auth.ErrRegistrationDisabled):
		return huma.Error403Forbidden("User registration is disabled")
	case errors.Is(err, auth.ErrSessionNotFound):
		return huma.Error404NotFound("Session not found")
	case errors.Is(err, auth.ErrUnauthorized):
		return huma.Error401Unauthorized("Authentication required")
	default:
		return huma.Error500InternalServerError("Internal server error")
	}
}
