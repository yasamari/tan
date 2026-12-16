package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
)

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

func registerPublicAuthRoutes(cfg config.Config, group *huma.Group, authSvc AuthService) {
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

func registerProtectedAuthRoutes(cfg config.Config, group *huma.Group, authSvc AuthService) {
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
