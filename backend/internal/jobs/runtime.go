package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivertype"
	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/settings"
)

var _ do.ShutdownerWithContextAndError = (*JobRuntime)(nil)

// JobRuntime owns the worker River client lifecycle and keeps periodic maintenance/sync
// schedules synchronized with global app_settings.
type JobRuntime struct {
	client *river.Client[*sql.Tx]
	cfg    config.WorkerConfig
	logger *slog.Logger

	mu                sync.Mutex
	started           bool
	hasVectorWorker   bool
	hasTagIndexWorker bool
	vectorHandle      rivertype.PeriodicJobHandle
	hasVectorHandle   bool
	tagIndexHandle    rivertype.PeriodicJobHandle
	hasTagIndexHandle bool
	vectorApplied     settings.VectorIndexSettings
	tagIndexApplied   settings.TagIndexSettings
}

// NewJobRuntime creates a River worker client using a pgx listener.
// Variant and tagger workers are registered when enabled in cfg; vector index and tag index
// workers are registered whenever provided and their periodic schedules follow settingsSvc.
func NewJobRuntime(
	cfg config.WorkerConfig,
	sqlDB *sql.DB,
	pool *pgxpool.Pool,
	variantWorker *GenerateImageVariantsWorker,
	tagWorker *TagImageWorker,
	vectorIndexWorker *MaintainVectorIndexWorker,
	tagIndexSyncWorker *SyncTagIndexWorker,
	bulkEnqueueWorker *BulkEnqueueTaskWorker,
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

	riverCfg := &river.Config{Logger: logger}
	workers := river.NewWorkers()
	queues := make(map[string]river.QueueConfig)

	if cfg.EnableImageVariantWorker {
		if variantWorker == nil {
			return nil, errors.New("variant worker must not be nil when enabled")
		}
		river.AddWorker(workers, variantWorker)
		queues[QueueImageVariants] = river.QueueConfig{MaxWorkers: cfg.ImageVariantConcurrency}
	}
	if cfg.EnableTaggerWorker {
		if tagWorker == nil {
			return nil, errors.New("tagger worker must not be nil when enabled")
		}
		river.AddWorker(workers, tagWorker)
		queues[QueueImageTagging] = river.QueueConfig{MaxWorkers: cfg.TaggerConcurrency}
	}
	if vectorIndexWorker != nil {
		river.AddWorker(workers, vectorIndexWorker)
		queues[QueueVectorIndex] = river.QueueConfig{MaxWorkers: 1}
	}
	if tagIndexSyncWorker != nil {
		river.AddWorker(workers, tagIndexSyncWorker)
		queues[QueueTagIndex] = river.QueueConfig{MaxWorkers: 1}
	}
	if bulkEnqueueWorker != nil && (cfg.EnableImageVariantWorker || cfg.EnableTaggerWorker) {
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
		logger:            logger,
		hasVectorWorker:   vectorIndexWorker != nil,
		hasTagIndexWorker: tagIndexSyncWorker != nil,
	}
	rt.reconcilePeriodicJobs(snap)

	if settingsSvc != nil {
		settingsSvc.OnChange(func(next settings.Snapshot) {
			rt.reconcilePeriodicJobs(next)
		})
	}

	return rt, nil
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
	if err := r.client.Start(ctx); err != nil {
		return fmt.Errorf("start river client: %w", err)
	}
	r.started = true
	r.logger.Info(
		"river workers started",
		"image_variants", r.cfg.EnableImageVariantWorker,
		"image_variant_concurrency", r.cfg.ImageVariantConcurrency,
		"image_tagging", r.cfg.EnableTaggerWorker,
		"tagger_concurrency", r.cfg.TaggerConcurrency,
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
