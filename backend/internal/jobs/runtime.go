package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivertype"
	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/settings"
)

var _ do.ShutdownerWithContextAndError = (*JobRuntime)(nil)

// defaultImportRescueStuckJobsAfter overrides River's 1-hour default when the URL import worker
// is enabled, so multi-hour/multi-day gallery-dl runs (which have their own 30m idle watchdog)
// are not prematurely rescued as stuck while still actively streaming.
const defaultImportRescueStuckJobsAfter = 7 * 24 * time.Hour

func resolveRescueStuckJobsAfter(cfg config.WorkerConfig) time.Duration {
	if cfg.RescueStuckJobsAfter > 0 {
		return cfg.RescueStuckJobsAfter
	}
	if cfg.EnableImportWorker {
		return defaultImportRescueStuckJobsAfter
	}
	return 0
}

type appliedImportSource struct {
	handle          rivertype.PeriodicJobHandle
	intervalMinutes int
}

// JobRuntime owns the worker River client lifecycle and keeps periodic maintenance/sync
// and gallery-dl import schedules synchronized with PostgreSQL.
type JobRuntime struct {
	client     *river.Client[*sql.Tx]
	cfg        config.WorkerConfig
	importRepo db.ImportRepository
	logger     *slog.Logger

	mu                sync.Mutex
	started           bool
	hasVectorWorker   bool
	hasTagIndexWorker bool
	hasTrashWorker    bool
	hasImportWorker   bool
	vectorHandle      rivertype.PeriodicJobHandle
	hasVectorHandle   bool
	tagIndexHandle    rivertype.PeriodicJobHandle
	hasTagIndexHandle bool
	trashHandle       rivertype.PeriodicJobHandle
	hasTrashHandle    bool
	vectorApplied     settings.VectorIndexSettings
	tagIndexApplied   settings.TagIndexSettings
	importHandles     map[uuid.UUID]appliedImportSource
}

// NewJobRuntime creates a River worker client using a pgx listener.
func NewJobRuntime(
	cfg config.WorkerConfig,
	sqlDB *sql.DB,
	pool *pgxpool.Pool,
	variantWorker *GenerateImageVariantsWorker,
	validationWorker *ValidateImageWorker,
	tagWorker *TagImageWorker,
	importWorker *ImportMediaWorker,
	vectorIndexWorker *MaintainVectorIndexWorker,
	tagIndexSyncWorker *SyncTagIndexWorker,
	trashPurgeWorker *PurgeTrashWorker,
	bulkEnqueueWorker *BulkEnqueueTaskWorker,
	importRepo db.ImportRepository,
	settingsSvc *settings.Service,
	logger *slog.Logger,
) (*JobRuntime, error) {
	if sqlDB == nil {
		return nil, errors.New("sql.DB must not be nil")
	}
	if pool == nil {
		return nil, errors.New("pgxpool must not be nil when workers are enabled")
	}
	if logger == nil {
		logger = slog.Default()
	}

	riverCfg := &river.Config{
		Logger:               logger,
		RescueStuckJobsAfter: resolveRescueStuckJobsAfter(cfg),
	}
	workers := river.NewWorkers()
	queues := make(map[string]river.QueueConfig)

	if cfg.EnableImageVariantWorker {
		if variantWorker == nil {
			return nil, errors.New("variant worker must not be nil when enabled")
		}
		river.AddWorker(workers, variantWorker)
		queues[QueueImageVariants] = river.QueueConfig{MaxWorkers: cfg.ImageVariantConcurrency}
	}
	if cfg.EnableValidationWorker {
		if validationWorker == nil {
			return nil, errors.New("validation worker must not be nil when enabled")
		}
		river.AddWorker(workers, validationWorker)
		queues[QueueImageValidation] = river.QueueConfig{MaxWorkers: cfg.ValidationConcurrency}
	}
	if cfg.EnableTaggerWorker {
		if tagWorker == nil {
			return nil, errors.New("tagger worker must not be nil when enabled")
		}
		river.AddWorker(workers, tagWorker)
		queues[QueueImageTagging] = river.QueueConfig{MaxWorkers: cfg.TaggerConcurrency}
	}
	if cfg.EnableImportWorker {
		if importWorker == nil {
			return nil, errors.New("import worker must not be nil when enabled")
		}
		river.AddWorker(workers, importWorker)
		queues[QueueURLImport] = river.QueueConfig{MaxWorkers: cfg.ImportConcurrency}
	}
	if vectorIndexWorker != nil {
		river.AddWorker(workers, vectorIndexWorker)
		queues[QueueVectorIndex] = river.QueueConfig{MaxWorkers: 1}
	}
	if tagIndexSyncWorker != nil {
		river.AddWorker(workers, tagIndexSyncWorker)
		queues[QueueTagIndex] = river.QueueConfig{MaxWorkers: 1}
	}
	if trashPurgeWorker != nil {
		river.AddWorker(workers, trashPurgeWorker)
		queues[QueueTrashPurge] = river.QueueConfig{MaxWorkers: 1}
	}
	if bulkEnqueueWorker != nil && (cfg.EnableImageVariantWorker || cfg.EnableValidationWorker || cfg.EnableTaggerWorker) {
		river.AddWorker(workers, bulkEnqueueWorker)
	}
	if len(queues) == 0 {
		return nil, errors.New("no River workers are registered")
	}

	snap := settings.DefaultSnapshot()
	if settingsSvc != nil {
		snap = settingsSvc.Snapshot()
	}

	riverCfg.Workers = workers
	riverCfg.Queues = queues

	client, err := river.NewClient(riverdatabasesql.NewWithPgxListener(sqlDB, pool), riverCfg)
	if err != nil {
		return nil, fmt.Errorf("create river worker client: %w", err)
	}

	rt := &JobRuntime{
		client:            client,
		cfg:               cfg,
		importRepo:        importRepo,
		logger:            logger,
		hasVectorWorker:   vectorIndexWorker != nil,
		hasTagIndexWorker: tagIndexSyncWorker != nil,
		hasTrashWorker:    trashPurgeWorker != nil,
		hasImportWorker:   cfg.EnableImportWorker && importWorker != nil,
		importHandles:     make(map[uuid.UUID]appliedImportSource),
	}
	rt.reconcilePeriodicJobs(snap)

	if settingsSvc != nil {
		settingsSvc.OnChange(func(next settings.Snapshot) {
			rt.reconcilePeriodicJobs(next)
		})
	}

	return rt, nil
}

// RegisterListener subscribes dynamic periodic import source reconciliation on the shared PostgreSQL event listener.
func (r *JobRuntime) RegisterListener(listener *events.Listener) {
	if listener == nil || !r.hasImportWorker || r.importRepo == nil {
		return
	}
	reload := func(ctx context.Context) {
		reloadCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := r.ReconcileImportSources(reloadCtx); err != nil && ctx.Err() == nil {
			r.logger.Warn("failed to reconcile periodic import sources", "error", err)
		}
	}
	listener.Subscribe(events.ChannelImportSourcesChanged, func(ctx context.Context, _ string) {
		reload(ctx)
	})
	listener.OnConnect(func(ctx context.Context) {
		reload(ctx)
	})
}

// ReconcileImportSources synchronizes River PeriodicJobs with enabled rows in import_sources.
func (r *JobRuntime) ReconcileImportSources(ctx context.Context) error {
	if !r.hasImportWorker || r.importRepo == nil {
		return nil
	}
	sources, err := r.importRepo.ListSources(ctx)
	if err != nil {
		return fmt.Errorf("list import sources: %w", err)
	}

	desired := make(map[uuid.UUID]db.ImportSource, len(sources))
	for _, src := range sources {
		if src.Enabled && src.IntervalMinutes >= 5 {
			desired[src.ID] = src
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	for id, applied := range r.importHandles {
		src, ok := desired[id]
		if !ok || src.IntervalMinutes != applied.intervalMinutes {
			r.client.PeriodicJobs().Remove(applied.handle)
			delete(r.importHandles, id)
		}
	}

	for id, src := range desired {
		if _, exists := r.importHandles[id]; exists {
			continue
		}
		sourceID := id
		handle := r.client.PeriodicJobs().Add(river.NewPeriodicJob(
			river.PeriodicInterval(time.Duration(src.IntervalMinutes)*time.Minute),
			func() (river.JobArgs, *river.InsertOpts) {
				sid := sourceID
				return ImportMediaArgs{
					SourceID: &sid,
					Trigger:  db.ImportTriggerPeriodic,
				}, nil
			},
			&river.PeriodicJobOpts{
				ID:         "import_source:" + id.String(),
				RunOnStart: false,
			},
		))
		r.importHandles[id] = appliedImportSource{
			handle:          handle,
			intervalMinutes: src.IntervalMinutes,
		}
	}
	return nil
}

func (r *JobRuntime) reconcilePeriodicJobs(snap settings.Snapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.hasVectorWorker {
		nextVec := snap.VectorIndex.Normalize()
		if !r.hasVectorHandle && nextVec.Enabled {
			r.vectorHandle = r.client.PeriodicJobs().Add(river.NewPeriodicJob(
				river.PeriodicInterval(nextVec.ParsedInterval()),
				func() (river.JobArgs, *river.InsertOpts) {
					return MaintainVectorIndexArgs{Force: false}, nil
				},
				&river.PeriodicJobOpts{
					ID:         KindMaintainVectorIndex,
					RunOnStart: false,
				},
			))
			r.hasVectorHandle = true
			r.vectorApplied = nextVec
		} else if r.hasVectorHandle && (!nextVec.Enabled || r.vectorApplied != nextVec) {
			r.client.PeriodicJobs().Remove(r.vectorHandle)
			r.hasVectorHandle = false
			if nextVec.Enabled {
				r.vectorHandle = r.client.PeriodicJobs().Add(river.NewPeriodicJob(
					river.PeriodicInterval(nextVec.ParsedInterval()),
					func() (river.JobArgs, *river.InsertOpts) {
						return MaintainVectorIndexArgs{Force: false}, nil
					},
					&river.PeriodicJobOpts{
						ID:         KindMaintainVectorIndex,
						RunOnStart: false,
					},
				))
				r.hasVectorHandle = true
			}
			r.vectorApplied = nextVec
		}
	}

	if r.hasTagIndexWorker {
		nextTag := snap.TagIndex.Normalize()
		if !r.hasTagIndexHandle && nextTag.Enabled {
			r.tagIndexHandle = r.client.PeriodicJobs().Add(river.NewPeriodicJob(
				river.PeriodicInterval(nextTag.ParsedInterval()),
				func() (river.JobArgs, *river.InsertOpts) {
					return SyncTagIndexArgs{Force: false}, nil
				},
				&river.PeriodicJobOpts{
					ID:         KindSyncTagIndex,
					RunOnStart: false,
				},
			))
			r.hasTagIndexHandle = true
			r.tagIndexApplied = nextTag
		} else if r.hasTagIndexHandle && (!nextTag.Enabled || r.tagIndexApplied.Enabled != nextTag.Enabled || r.tagIndexApplied.SyncIntervalMinutes != nextTag.SyncIntervalMinutes) {
			r.client.PeriodicJobs().Remove(r.tagIndexHandle)
			r.hasTagIndexHandle = false
			if nextTag.Enabled {
				r.tagIndexHandle = r.client.PeriodicJobs().Add(river.NewPeriodicJob(
					river.PeriodicInterval(nextTag.ParsedInterval()),
					func() (river.JobArgs, *river.InsertOpts) {
						return SyncTagIndexArgs{Force: false}, nil
					},
					&river.PeriodicJobOpts{
						ID:         KindSyncTagIndex,
						RunOnStart: false,
					},
				))
				r.hasTagIndexHandle = true
			}
			r.tagIndexApplied = nextTag
		} else {
			r.tagIndexApplied = nextTag
		}
	}

	if r.hasTrashWorker && !r.hasTrashHandle {
		// Runs daily to purge expired trash (when enabled) and sweep any pending deleted_blobs outbox rows.
		r.trashHandle = r.client.PeriodicJobs().Add(river.NewPeriodicJob(
			river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) {
				return PurgeTrashArgs{}, nil
			},
			&river.PeriodicJobOpts{
				ID:         KindPurgeTrash,
				RunOnStart: false,
			},
		))
		r.hasTrashHandle = true
	}
}

// Shutdown implements do.ShutdownerWithContextAndError.
func (r *JobRuntime) Shutdown(ctx context.Context) error {
	return r.Stop(ctx)
}

// Start launches background queue processing.
func (r *JobRuntime) Start(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return nil
	}
	if r.hasImportWorker && r.importRepo != nil {
		r.mu.Unlock()
		if recovered, err := r.importRepo.RecoverStaleRuns(ctx); err != nil {
			r.logger.Warn("failed to recover stale import runs on startup", "error", err)
		} else if recovered > 0 {
			r.logger.Warn("recovered stale import runs from prior crash", "count", recovered)
		}
		if err := r.ReconcileImportSources(ctx); err != nil {
			r.logger.Warn("initial import source periodic reconciliation failed", "error", err)
		}
		r.mu.Lock()
	}
	if err := r.client.Start(ctx); err != nil {
		return fmt.Errorf("start river client: %w", err)
	}
	r.started = true
	r.logger.Info(
		"river workers started",
		"image_variants", r.cfg.EnableImageVariantWorker,
		"image_variant_concurrency", r.cfg.ImageVariantConcurrency,
		"image_validation", r.cfg.EnableValidationWorker,
		"validation_concurrency", r.cfg.ValidationConcurrency,
		"image_tagging", r.cfg.EnableTaggerWorker,
		"tagger_concurrency", r.cfg.TaggerConcurrency,
		"url_import", r.cfg.EnableImportWorker,
		"import_concurrency", r.cfg.ImportConcurrency,
		"rescue_stuck_jobs_after", resolveRescueStuckJobsAfter(r.cfg),
		"import_periodic_sources", len(r.importHandles),
		"vector_index", r.hasVectorWorker && r.vectorApplied.Enabled,
		"vector_index_interval_minutes", r.vectorApplied.MaintenanceIntervalMinutes,
		"tag_index_sync", r.hasTagIndexWorker && r.tagIndexApplied.Enabled,
		"tag_index_sync_interval_minutes", r.tagIndexApplied.SyncIntervalMinutes,
	)
	return nil
}

// Stop gracefully shuts down background queue processing if it was started.
func (r *JobRuntime) Stop(ctx context.Context) error {
	r.mu.Lock()
	if !r.started {
		r.mu.Unlock()
		return nil
	}
	r.started = false
	r.mu.Unlock()
	if err := r.client.Stop(ctx); err != nil {
		return fmt.Errorf("stop river client: %w", err)
	}
	return nil
}
