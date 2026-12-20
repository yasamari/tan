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
	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
)

var _ do.ShutdownerWithContextAndError = (*JobRuntime)(nil)

// JobRuntime owns the worker River client lifecycle. It is only constructed on worker instances.
type JobRuntime struct {
	client  *river.Client[*sql.Tx]
	cfg     config.WorkerConfig
	logger  *slog.Logger

	mu      sync.Mutex
	started bool
}

// NewJobRuntime creates a River worker client using a pgx listener.
// Only workers enabled in cfg are registered, and cfg must enable at least one worker.
func NewJobRuntime(
	cfg config.WorkerConfig,
	sqlDB *sql.DB,
	pool *pgxpool.Pool,
	variantWorker *GenerateImageVariantsWorker,
	tagWorker *TagImageWorker,
	vectorIndexWorker *MaintainVectorIndexWorker,
	tagIndexSyncWorker *SyncTagIndexWorker,
	bulkEnqueueWorker *BulkEnqueueTaskWorker,
	logger *slog.Logger,
) (*JobRuntime, error) {
	if sqlDB == nil {
		return nil, errors.New("sql.DB must not be nil")
	}
	if pool == nil {
		return nil, errors.New("pgxpool must not be nil when workers are enabled")
	}
	if !cfg.HasWorkers() {
		return nil, errors.New("no River workers are enabled")
	}
	if logger == nil {
		logger = slog.Default()
	}

	riverCfg := &river.Config{Logger: logger}
	workers := river.NewWorkers()
	if cfg.EnableImageVariantWorker {
		if variantWorker == nil {
			return nil, errors.New("variant worker must not be nil when enabled")
		}
		river.AddWorker(workers, variantWorker)
	}
	if cfg.EnableTaggerWorker {
		if tagWorker == nil {
			return nil, errors.New("tagger worker must not be nil when enabled")
		}
		river.AddWorker(workers, tagWorker)
	}
	if cfg.EnableVectorIndexWorker {
		if vectorIndexWorker == nil {
			return nil, errors.New("vector index worker must not be nil when enabled")
		}
		river.AddWorker(workers, vectorIndexWorker)
	}
	if cfg.EnableTagIndexSyncWorker {
		if tagIndexSyncWorker == nil {
			return nil, errors.New("tag index sync worker must not be nil when enabled")
		}
		river.AddWorker(workers, tagIndexSyncWorker)
	}
	if bulkEnqueueWorker != nil && (cfg.EnableImageVariantWorker || cfg.EnableTaggerWorker) {
		river.AddWorker(workers, bulkEnqueueWorker)
	}
	riverCfg.Workers = workers

	queues := make(map[string]river.QueueConfig)
	var periodicJobs []*river.PeriodicJob
	if cfg.EnableImageVariantWorker {
		queues[QueueImageVariants] = river.QueueConfig{MaxWorkers: cfg.ImageVariantConcurrency}
	}
	if cfg.EnableTaggerWorker {
		queues[QueueImageTagging] = river.QueueConfig{MaxWorkers: cfg.TaggerConcurrency}
	}
	if cfg.EnableVectorIndexWorker {
		queues[QueueVectorIndex] = river.QueueConfig{MaxWorkers: 1}
		periodicJobs = append(periodicJobs, river.NewPeriodicJob(
			river.PeriodicInterval(cfg.VectorIndexMaintenanceInterval),
			func() (river.JobArgs, *river.InsertOpts) {
				return MaintainVectorIndexArgs{Force: false}, nil
			},
			&river.PeriodicJobOpts{
				ID:         KindMaintainVectorIndex,
				RunOnStart: false,
			},
		))
	}
	if cfg.EnableTagIndexSyncWorker {
		queues[QueueTagIndex] = river.QueueConfig{MaxWorkers: 1}
		periodicJobs = append(periodicJobs, river.NewPeriodicJob(
			river.PeriodicInterval(cfg.TagIndexSyncInterval),
			func() (river.JobArgs, *river.InsertOpts) {
				return SyncTagIndexArgs{Force: false}, nil
			},
			&river.PeriodicJobOpts{
				ID:         KindSyncTagIndex,
				RunOnStart: false,
			},
		))
	}
	if len(periodicJobs) > 0 {
		riverCfg.PeriodicJobs = periodicJobs
	}
	riverCfg.Queues = queues

	client, err := river.NewClient(riverdatabasesql.NewWithPgxListener(sqlDB, pool), riverCfg)
	if err != nil {
		return nil, fmt.Errorf("create river worker client: %w", err)
	}
	return &JobRuntime{
		client: client,
		cfg:    cfg,
		logger: logger,
	}, nil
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
		"vector_index", r.cfg.EnableVectorIndexWorker,
		"vector_index_interval", r.cfg.VectorIndexMaintenanceInterval.String(),
		"tag_index_sync", r.cfg.EnableTagIndexSyncWorker,
		"tag_index_sync_interval", r.cfg.TagIndexSyncInterval.String(),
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
