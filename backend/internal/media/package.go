package media

import (
	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
)

// Package provides the image, library, and tag media services.
var Package = do.Package(
	do.Lazy(provideImageService),
	do.Lazy(provideLibraryService),
	do.Lazy(provideTagService),
)

func provideImageService(i do.Injector) (*ImageService, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	tx := do.MustInvoke[db.Transactor](i)
	store := do.MustInvoke[storage.Store](i)
	processor := do.MustInvoke[imaging.Processor](i)
	cfg := do.MustInvoke[config.Config](i)
	enqueuer := do.MustInvoke[VariantJobEnqueuer](i)
	return NewImageService(repo, tagRepo, tx, store, processor, cfg.Storage.MaxUploadBytes, enqueuer), nil
}

func provideLibraryService(i do.Injector) (*LibraryService, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	return NewLibraryService(repo), nil
}

func provideTagService(i do.Injector) (*TagService, error) {
	tagRepo := do.MustInvoke[db.TagRepository](i)
	return NewTagService(tagRepo), nil
}
