package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
)

// SessionResponse represents the expiry of the current stateless session cookie.
type SessionResponse struct {
	ExpiresAt time.Time `json:"expires_at" doc:"Session expiration timestamp"`
}

type LoginInput struct {
	Body struct {
		Password string `json:"password" minLength:"1" maxLength:"1024" doc:"Shared library password"`
	}
}

type LoginOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie" doc:"Session cookie header"`
	Body      struct {
		Session SessionResponse `json:"session"`
	}
}

type MeOutput struct {
	Body struct {
		Session SessionResponse `json:"session"`
	}
}

type LogoutOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie" doc:"Cleared session cookie header"`
}

func registerPublicAuthRoutes(cfg config.Config, group *huma.Group, authSvc AuthService) {
	huma.Register(group, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/auth/login",
		Summary:     "Log in",
		Description: "Authenticates with the shared library password and issues a signed HttpOnly session cookie.",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *LoginInput) (*LoginOutput, error) {
		res, err := authSvc.Login(ctx, auth.LoginParams{Password: input.Body.Password})
		if err != nil {
			return nil, mapAuthError(err)
		}

		out := &LoginOutput{}
		out.SetCookie = buildSessionCookie(cfg.Auth, res.RawToken, res.ExpiresAt)
		out.Body.Session = SessionResponse{ExpiresAt: res.ExpiresAt}
		return out, nil
	})
}

func registerProtectedAuthRoutes(cfg config.Config, group *huma.Group) {
	huma.Register(group, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/auth/logout",
		Summary:       "Log out",
		Description:   "Clears the session cookie.",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(_ context.Context, _ *struct{}) (*LogoutOutput, error) {
		out := &LogoutOutput{}
		out.SetCookie = clearSessionCookie(cfg.Auth)
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "getMe",
		Method:      http.MethodGet,
		Path:        "/auth/me",
		Summary:     "Get session status",
		Description: "Returns the expiration of the authenticated session cookie.",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		out := &MeOutput{}
		out.Body.Session = SessionResponse{ExpiresAt: authCtx.ExpiresAt}
		return out, nil
	})
}

func mapAuthError(err error) error {
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		return huma.Error401Unauthorized("Invalid password")
	case errors.Is(err, auth.ErrUnauthorized):
		return huma.Error401Unauthorized("Authentication required")
	default:
		return huma.Error500InternalServerError("Internal server error")
	}
}
