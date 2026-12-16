package jobs

import (
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
)

// Package provides the River job worker, job manager, and admin job service.
var Package = do.Package(
	do.Lazy(provideGenerateImageVariantsWorker),
	do.Lazy(provideManager),
	do.Bind[*Manager, AdminService](),
)

func provideGenerateImageVariantsWorker(i do.Injector) (*GenerateImageVariantsWorker, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	store := do.MustInvoke[storage.Store](i)
	processor := do.MustInvoke[imaging.Processor](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewGenerateImageVariantsWorker(repo, store, processor, logger), nil
}

func provideManager(i do.Injector) (*Manager, error) {
	cfg := do.MustInvoke[config.Config](i)
	handle := do.MustInvoke[*db.Handle](i)
	repo := do.MustInvoke[db.ImageRepository](i)
	worker := do.MustInvoke[*GenerateImageVariantsWorker](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewManager(cfg, handle.Pool, repo, worker, logger)
}
