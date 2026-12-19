package api

import (
	"net/http"
	"time"

	"github.com/yasamari/tan/backend/internal/config"
)

func buildSessionCookie(cfg config.AuthConfig, rawToken string, expiresAt time.Time) http.Cookie {
	maxAge := max(int(time.Until(expiresAt).Seconds()), 0)
	return http.Cookie{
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

func clearSessionCookie(cfg config.AuthConfig) http.Cookie {
	return http.Cookie{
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
