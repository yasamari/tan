package media

import (
	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/settings"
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
	settingsSvc := do.MustInvoke[*settings.Service](i)
	enqueuer := do.MustInvoke[VariantJobEnqueuer](i)
	svc := NewImageService(repo, tagRepo, tx, store, processor, settingsSvc.MaxUploadBytes, enqueuer)
	if notifier, err := do.Invoke[events.Notifier](i); err == nil {
		svc.SetNotifier(notifier)
	}
	return svc, nil
}

func provideLibraryService(i do.Injector) (*LibraryService, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	return NewLibraryService(repo), nil
}

func provideTagService(i do.Injector) (*TagService, error) {
	tagRepo := do.MustInvoke[db.TagRepository](i)
	return NewTagService(tagRepo), nil
}
