package media

import (
	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
)

// Package provides the media upload service.
var Package = do.Package(
	do.Lazy(provideService),
)

func provideService(i do.Injector) (*Service, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	tx := do.MustInvoke[db.Transactor](i)
	store := do.MustInvoke[storage.Store](i)
	processor := do.MustInvoke[imaging.Processor](i)
	cfg := do.MustInvoke[config.Config](i)
	enqueuer := do.MustInvoke[VariantJobEnqueuer](i)
	return NewService(repo, tagRepo, tx, store, processor, cfg.MaxUploadBytes, enqueuer), nil
}
