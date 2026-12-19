package jobs

import (
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/tagger"
)

// Package provides the River job workers, runtime, enqueuer, and admin job service.
var Package = do.Package(
	do.Lazy(provideGenerateImageVariantsWorker),
	do.Lazy(provideTagImageWorker),
	do.Lazy(provideMaintainVectorIndexWorker),
	do.Lazy(provideBulkEnqueueTaskWorker),
	do.Lazy(provideJobEnqueuer),
	do.Lazy(provideJobRuntime),
	do.Lazy(provideAdminService),
)

func provideGenerateImageVariantsWorker(i do.Injector) (*GenerateImageVariantsWorker, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	store := do.MustInvoke[storage.Store](i)
	processor := do.MustInvoke[imaging.Processor](i)
	enqueuer := do.MustInvoke[*JobEnqueuer](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewGenerateImageVariantsWorker(repo, store, processor, tagRepo, enqueuer, logger), nil
}

func provideTagImageWorker(i do.Injector) (*TagImageWorker, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	store := do.MustInvoke[storage.Store](i)
	taggerSvc := do.MustInvoke[tagger.Tagger](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewTagImageWorker(repo, tagRepo, store, taggerSvc, logger), nil
}

func provideMaintainVectorIndexWorker(i do.Injector) (*MaintainVectorIndexWorker, error) {
	vectorIndexRepo := do.MustInvoke[db.VectorIndexRepository](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewMaintainVectorIndexWorker(vectorIndexRepo, logger), nil
}

func provideBulkEnqueueTaskWorker(i do.Injector) (*BulkEnqueueTaskWorker, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	enqueuer := do.MustInvoke[*JobEnqueuer](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewBulkEnqueueTaskWorker(repo, tagRepo, enqueuer, logger), nil
}

func provideJobEnqueuer(i do.Injector) (*JobEnqueuer, error) {
	handle := do.MustInvoke[*db.Handle](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewJobEnqueuer(handle.SQL, logger)
}

func provideJobRuntime(i do.Injector) (*JobRuntime, error) {
	cfg := do.MustInvoke[config.Config](i)
	handle := do.MustInvoke[*db.Handle](i)
	logger := do.MustInvoke[*slog.Logger](i)

	var (
		variantWorker     *GenerateImageVariantsWorker
		tagWorker         *TagImageWorker
		vectorIndexWorker *MaintainVectorIndexWorker
		bulkEnqueueWorker *BulkEnqueueTaskWorker
		err               error
	)
	if cfg.Worker.EnableImageVariantWorker {
		variantWorker, err = do.Invoke[*GenerateImageVariantsWorker](i)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Worker.EnableTaggerWorker {
		tagWorker, err = do.Invoke[*TagImageWorker](i)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Worker.EnableVectorIndexWorker {
		vectorIndexWorker, err = do.Invoke[*MaintainVectorIndexWorker](i)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Worker.EnableImageVariantWorker || cfg.Worker.EnableTaggerWorker {
		bulkEnqueueWorker, err = do.Invoke[*BulkEnqueueTaskWorker](i)
		if err != nil {
			return nil, err
		}
	}
	return NewJobRuntime(
		cfg.Worker,
		handle.SQL,
		handle.Pool,
		variantWorker,
		tagWorker,
		vectorIndexWorker,
		bulkEnqueueWorker,
		logger,
	)
}

func provideAdminService(i do.Injector) (*AdminService, error) {
	enqueuer := do.MustInvoke[*JobEnqueuer](i)
	handle := do.MustInvoke[*db.Handle](i)
	repo := do.MustInvoke[db.ImageRepository](i)
	vectorIndexRepo := do.MustInvoke[db.VectorIndexRepository](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewAdminService(enqueuer, handle, repo, vectorIndexRepo, logger), nil
}
