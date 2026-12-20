package settings

import (
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/db"
)

// Package provides the global app settings repository and synchronized service.
var Package = do.Package(
	do.Lazy(provideRepository),
	do.Bind[*BunRepository, Repository](),
	do.Lazy(provideService),
)

func provideRepository(i do.Injector) (*BunRepository, error) {
	h := do.MustInvoke[*db.Handle](i)
	return NewRepository(h.Bun), nil
}

func provideService(i do.Injector) (*Service, error) {
	repo := do.MustInvoke[Repository](i)
	h := do.MustInvoke[*db.Handle](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewService(repo, h.Pool, logger), nil
}
