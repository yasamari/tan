package jobs

import (
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/classifier"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/importer"
	"github.com/yasamari/tan/backend/internal/importer/parser"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/settings"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/tagger"
)

// Package provides the River job workers, runtime, enqueuer, and admin job service.
var Package = do.Package(
	do.Lazy(provideGenerateImageVariantsWorker),
	do.Lazy(provideValidateImageWorker),
	do.Lazy(provideTagImageWorker),
	do.Lazy(provideImportMediaWorker),
	do.Lazy(provideMaintainVectorIndexWorker),
	do.Lazy(provideSyncTagIndexWorker),
	do.Lazy(providePurgeTrashWorker),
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
	w := NewGenerateImageVariantsWorker(repo, store, processor, tagRepo, enqueuer, logger)
	w.SetValidationEnqueuer(enqueuer)
	if notifier, err := do.Invoke[events.Notifier](i); err == nil {
		w.SetNotifier(notifier)
	}
	return w, nil
}

func provideValidateImageWorker(i do.Injector) (*ValidateImageWorker, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	validationRepo := do.MustInvoke[db.ValidationRepository](i)
	store := do.MustInvoke[storage.Store](i)
	pipeline := do.MustInvoke[classifier.Pipeline](i)
	settingsSvc := do.MustInvoke[*settings.Service](i)
	enqueuer := do.MustInvoke[*JobEnqueuer](i)
	logger := do.MustInvoke[*slog.Logger](i)
	w := NewValidateImageWorker(repo, tagRepo, validationRepo, store, pipeline, settingsSvc, enqueuer, logger)
	if tx, err := do.Invoke[db.Transactor](i); err == nil {
		w.SetTransactor(tx)
	}
	if notifier, err := do.Invoke[events.Notifier](i); err == nil {
		w.SetNotifier(notifier)
	}
	return w, nil
}

func provideImportMediaWorker(i do.Injector) (*ImportMediaWorker, error) {
	importRepo := do.MustInvoke[db.ImportRepository](i)
	runner := do.MustInvoke[*importer.Runner](i)
	parserReg := do.MustInvoke[*parser.Registry](i)
	ingester := do.MustInvoke[*media.ImageService](i)
	settingsSvc := do.MustInvoke[*settings.Service](i)
	logger := do.MustInvoke[*slog.Logger](i)
	w := NewImportMediaWorker(importRepo, runner, parserReg, ingester, settingsSvc, logger)
	if cipher, err := do.Invoke[*importer.CredentialCipher](i); err == nil {
		w.SetCredentialCipher(cipher)
	}
	if notifier, err := do.Invoke[events.Notifier](i); err == nil {
		w.SetNotifier(notifier)
	}
	return w, nil
}

func provideTagImageWorker(i do.Injector) (*TagImageWorker, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	store := do.MustInvoke[storage.Store](i)
	taggerSvc := do.MustInvoke[tagger.Tagger](i)
	logger := do.MustInvoke[*slog.Logger](i)
	w := NewTagImageWorker(repo, tagRepo, store, taggerSvc, logger)
	if notifier, err := do.Invoke[events.Notifier](i); err == nil {
		w.SetNotifier(notifier)
	}
	return w, nil
}

func provideMaintainVectorIndexWorker(i do.Injector) (*MaintainVectorIndexWorker, error) {
	vectorIndexRepo := do.MustInvoke[db.VectorIndexRepository](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewMaintainVectorIndexWorker(vectorIndexRepo, logger), nil
}

func provideSyncTagIndexWorker(i do.Injector) (*SyncTagIndexWorker, error) {
	tagIndexRepo := do.MustInvoke[db.TagIndexRepository](i)
	settingsSvc := do.MustInvoke[*settings.Service](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewSyncTagIndexWorker(tagIndexRepo, nil, settingsSvc, logger), nil
}

func providePurgeTrashWorker(i do.Injector) (*PurgeTrashWorker, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	store := do.MustInvoke[storage.Store](i)
	settingsSvc := do.MustInvoke[*settings.Service](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewPurgeTrashWorker(repo, store, settingsSvc, logger), nil
}

func provideBulkEnqueueTaskWorker(i do.Injector) (*BulkEnqueueTaskWorker, error) {
	repo := do.MustInvoke[db.ImageRepository](i)
	tagRepo := do.MustInvoke[db.TagRepository](i)
	enqueuer := do.MustInvoke[*JobEnqueuer](i)
	logger := do.MustInvoke[*slog.Logger](i)
	w := NewBulkEnqueueTaskWorker(repo, tagRepo, enqueuer, logger)
	if valRepo, err := do.Invoke[db.ValidationRepository](i); err == nil {
		w.SetValidationRepository(valRepo)
	}
	return w, nil
}

func provideJobEnqueuer(i do.Injector) (*JobEnqueuer, error) {
	handle := do.MustInvoke[*db.Handle](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewJobEnqueuer(handle.SQL, logger)
}

func provideJobRuntime(i do.Injector) (*JobRuntime, error) {
	cfg := do.MustInvoke[config.Config](i)
	handle := do.MustInvoke[*db.Handle](i)
	settingsSvc := do.MustInvoke[*settings.Service](i)
	logger := do.MustInvoke[*slog.Logger](i)

	var (
		variantWorker      *GenerateImageVariantsWorker
		validationWorker   *ValidateImageWorker
		tagWorker          *TagImageWorker
		importWorker       *ImportMediaWorker
		vectorIndexWorker  *MaintainVectorIndexWorker
		tagIndexSyncWorker *SyncTagIndexWorker
		trashPurgeWorker   *PurgeTrashWorker
		bulkEnqueueWorker  *BulkEnqueueTaskWorker
		importRepo         db.ImportRepository
		err                error
	)
	if cfg.Worker.EnableImageVariantWorker {
		variantWorker, err = do.Invoke[*GenerateImageVariantsWorker](i)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Worker.EnableValidationWorker {
		validationWorker, err = do.Invoke[*ValidateImageWorker](i)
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
	if cfg.Worker.EnableImportWorker {
		importWorker, err = do.Invoke[*ImportMediaWorker](i)
		if err != nil {
			return nil, err
		}
		importRepo, err = do.Invoke[db.ImportRepository](i)
		if err != nil {
			return nil, err
		}
	}
	vectorIndexWorker, err = do.Invoke[*MaintainVectorIndexWorker](i)
	if err != nil {
		return nil, err
	}
	tagIndexSyncWorker, err = do.Invoke[*SyncTagIndexWorker](i)
	if err != nil {
		return nil, err
	}
	if cfg.NeedsStorage() {
		trashPurgeWorker, err = do.Invoke[*PurgeTrashWorker](i)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Worker.EnableImageVariantWorker || cfg.Worker.EnableValidationWorker || cfg.Worker.EnableTaggerWorker {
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
		validationWorker,
		tagWorker,
		importWorker,
		vectorIndexWorker,
		tagIndexSyncWorker,
		trashPurgeWorker,
		bulkEnqueueWorker,
		importRepo,
		settingsSvc,
		logger,
	)
}

func provideAdminService(i do.Injector) (*AdminService, error) {
	enqueuer := do.MustInvoke[*JobEnqueuer](i)
	handle := do.MustInvoke[*db.Handle](i)
	repo := do.MustInvoke[db.ImageRepository](i)
	vectorIndexRepo := do.MustInvoke[db.VectorIndexRepository](i)
	tagIndexRepo := do.MustInvoke[db.TagIndexRepository](i)
	logger := do.MustInvoke[*slog.Logger](i)
	svc := NewAdminService(enqueuer, handle, repo, vectorIndexRepo, tagIndexRepo, logger)
	if importRepo, err := do.Invoke[db.ImportRepository](i); err == nil {
		svc.SetImportRepository(importRepo)
	}
	return svc, nil
}
