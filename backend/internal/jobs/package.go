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

// Package provides the River job workers, job manager, and admin job service.
var Package = do.Package(
	do.Lazy(provideGenerateImageVariantsWorker),
	do.Lazy(provideTagImageWorker),
	do.Lazy(provideMaintainVectorIndexWorker),
	do.Lazy(provideBulkEnqueueTaskWorker),
	do.Lazy(provideManager),
	do.Bind[*Manager, AdminService](),
)

func provideGenerateImageVariantsWorker(i do.Injector) (*GenerateImageVariantsWorker, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	store := do.MustInvoke[storage.Store](i)
	processor := do.MustInvoke[imaging.Processor](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewGenerateImageVariantsWorker(repo, store, processor, tagRepo, nil, logger), nil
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
	logger := do.MustInvoke[*slog.Logger](i)
	return NewBulkEnqueueTaskWorker(repo, tagRepo, logger), nil
}

func provideManager(i do.Injector) (*Manager, error) {
	cfg := do.MustInvoke[config.Config](i)
	handle := do.MustInvoke[*db.Handle](i)
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	vectorIndexRepo := do.MustInvoke[db.VectorIndexRepository](i)
	variantWorker := do.MustInvoke[*GenerateImageVariantsWorker](i)
	tagWorker := do.MustInvoke[*TagImageWorker](i)
	vectorIndexWorker := do.MustInvoke[*MaintainVectorIndexWorker](i)
	bulkEnqueueWorker := do.MustInvoke[*BulkEnqueueTaskWorker](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewManager(
		cfg,
		handle.SQL,
		handle.Bun,
		handle.Pool,
		repo,
		tagRepo,
		vectorIndexRepo,
		variantWorker,
		tagWorker,
		vectorIndexWorker,
		bulkEnqueueWorker,
		logger,
	)
}
