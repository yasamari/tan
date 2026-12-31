package media

import (
	"context"
	"log/slog"
	"time"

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
	if postRepo, err := do.Invoke[db.PostRepository](i); err == nil {
		svc.SetPostRepository(postRepo)
	}
	if valRepo, err := do.Invoke[db.ValidationRepository](i); err == nil {
		svc.SetValidationRepository(valRepo)
	}
	if importRepo, err := do.Invoke[db.ImportRepository](i); err == nil {
		svc.SetArchiveRecorder(importRepo)
	}
	if valEnqueuer, err := do.Invoke[ValidationJobEnqueuer](i); err == nil {
		svc.SetValidationEnqueuer(valEnqueuer)
	}
	if tagEnqueuer, err := do.Invoke[TaggerJobEnqueuer](i); err == nil {
		svc.SetTaggerEnqueuer(tagEnqueuer)
	}
	if notifier, err := do.Invoke[events.Notifier](i); err == nil {
		svc.SetNotifier(notifier)
	}
	if logger, err := do.Invoke[*slog.Logger](i); err == nil {
		svc.SetLogger(logger)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		svc.DrainDeletedBlobs(ctx)
	}()
	return svc, nil
}

func provideLibraryService(i do.Injector) (*LibraryService, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	svc := NewLibraryService(repo)
	if postRepo, err := do.Invoke[db.PostRepository](i); err == nil {
		svc.SetPostRepository(postRepo)
	}
	if savedSearchRepo, err := do.Invoke[db.SavedSearchRepository](i); err == nil {
		svc.SetSavedSearchRepository(savedSearchRepo)
	}
	return svc, nil
}

func provideTagService(i do.Injector) (*TagService, error) {
	tagRepo := do.MustInvoke[db.TagRepository](i)
	return NewTagService(tagRepo), nil
}
