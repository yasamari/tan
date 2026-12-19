package auth

import (
	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
)

// Package provides the single-password authentication service.
var Package = do.Package(
	do.Lazy(provideService),
)

func provideService(i do.Injector) (*Service, error) {
	cfg := do.MustInvoke[config.Config](i)
	return NewService(cfg.Auth)
}
