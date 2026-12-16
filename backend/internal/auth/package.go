package auth

import (
	"log/slog"
	"time"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
)

// Package provides password hashing, authentication service, and session cleanup services.
var Package = do.Package(
	do.Lazy(providePasswordHasher),
	do.Bind[*PasswordHasher, Hasher](),
	do.Lazy(provideService),
	do.Lazy(provideSessionCleaner),
)

func providePasswordHasher(_ do.Injector) (*PasswordHasher, error) {
	return NewPasswordHasher()
}

func provideService(i do.Injector) (*Service, error) {
	repo := do.MustInvoke[db.AuthRepository](i)
	hasher := do.MustInvoke[Hasher](i)
	cfg := do.MustInvoke[config.Config](i)
	return NewService(repo, hasher, cfg.SessionTTL, cfg.AllowRegistration), nil
}

func provideSessionCleaner(i do.Injector) (*SessionCleaner, error) {
	svc := do.MustInvoke[*Service](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewSessionCleaner(svc, logger, time.Hour), nil
}
