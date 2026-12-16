package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
)

var _ do.ShutdownerWithContextAndError = (*Manager)(nil)

// Manager owns the RiverQueue client lifecycle, job enqueueing, and admin inspection operations.
type Manager struct {
	client          *river.Client[pgx.Tx]
	pool            *pgxpool.Pool
	imageRepo       db.ImageRepository
	tagRepo         db.TagRepository
	vectorIndexRepo db.VectorIndexRepository
	cfg             config.Config
	logger          *slog.Logger
	workerEnabled   bool

	mu      sync.Mutex
	started bool
}

// NewManager initializes a River client using riverpgxv5.
// When no background worker feature is enabled, the client operates in insert/admin-only mode
// without registering queues or starting worker loops.
func NewManager(
	cfg config.Config,
	pool *pgxpool.Pool,
	imageRepo db.ImageRepository,
	tagRepo db.TagRepository,
	vectorIndexRepo db.VectorIndexRepository,
	variantWorker *GenerateImageVariantsWorker,
	tagWorker *TagImageWorker,
	vectorIndexWorker *MaintainVectorIndexWorker,
	bulkEnqueueWorker *BulkEnqueueTaskWorker,
	logger *slog.Logger,
) (*Manager, error) {
	if pool == nil {
		return nil, errors.New("pgxpool must not be nil")
	}
	if logger == nil {
		logger = slog.Default()
	}

	riverCfg := &river.Config{
		Logger: logger,
	}

	workers := river.NewWorkers()
	registeredWorkers := 0
	if variantWorker != nil {
		river.AddWorker(workers, variantWorker)
		registeredWorkers++
	}
	if tagWorker != nil {
		river.AddWorker(workers, tagWorker)
		registeredWorkers++
	}
	if vectorIndexWorker != nil {
		river.AddWorker(workers, vectorIndexWorker)
		registeredWorkers++
	}
	if bulkEnqueueWorker != nil {
		river.AddWorker(workers, bulkEnqueueWorker)
		registeredWorkers++
	}
	if registeredWorkers > 0 {
		riverCfg.Workers = workers
	} else {
		riverCfg.SkipUnknownJobCheck = true
	}

	queues := make(map[string]river.QueueConfig)
	if cfg.EnableImageVariantWorker {
		queues[QueueImageVariants] = river.QueueConfig{MaxWorkers: cfg.ImageVariantWorkerConcurrency}
	}
	if cfg.EnableTaggerWorker {
		queues[QueueImageTagging] = river.QueueConfig{MaxWorkers: cfg.TaggerWorkerConcurrency}
	}
	if cfg.EnableVectorIndexWorker {
		queues[QueueVectorIndex] = river.QueueConfig{MaxWorkers: 1}
		riverCfg.PeriodicJobs = []*river.PeriodicJob{
			river.NewPeriodicJob(
				river.PeriodicInterval(cfg.VectorIndexMaintenanceInterval),
				func() (river.JobArgs, *river.InsertOpts) {
					return MaintainVectorIndexArgs{Force: false}, nil
				},
				&river.PeriodicJobOpts{
					ID:         KindMaintainVectorIndex,
					RunOnStart: false,
				},
			),
		}
	}
	if len(queues) > 0 {
		riverCfg.Queues = queues
	}

	client, err := river.NewClient(riverpgxv5.New(pool), riverCfg)
	if err != nil {
		return nil, fmt.Errorf("create river client: %w", err)
	}

	return &Manager{
		client:          client,
		pool:            pool,
		imageRepo:       imageRepo,
		tagRepo:         tagRepo,
		vectorIndexRepo: vectorIndexRepo,
		cfg:             cfg,
		logger:          logger,
		workerEnabled:   cfg.HasWorkers(),
	}, nil
}

// Shutdown implements do.ShutdownerWithContextAndError.
func (m *Manager) Shutdown(ctx context.Context) error {
	return m.Stop(ctx)
}

// Start launches background queue processing when at least one worker feature is enabled.
func (m *Manager) Start(ctx context.Context) error {
	if !m.workerEnabled {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		return nil
	}
	if err := m.client.Start(ctx); err != nil {
		return fmt.Errorf("start river client: %w", err)
	}
	m.started = true
	m.logger.Info(
		"river workers started",
		"image_variants", m.cfg.EnableImageVariantWorker,
		"image_variant_concurrency", m.cfg.ImageVariantWorkerConcurrency,
		"image_tagging", m.cfg.EnableTaggerWorker,
		"tagger_concurrency", m.cfg.TaggerWorkerConcurrency,
		"vector_index", m.cfg.EnableVectorIndexWorker,
		"vector_index_interval", m.cfg.VectorIndexMaintenanceInterval.String(),
	)
	return nil
}

// Stop gracefully shuts down background queue processing if it was started.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return nil
	}
	m.started = false
	m.mu.Unlock()

	if err := m.client.Stop(ctx); err != nil {
		return fmt.Errorf("stop river client: %w", err)
	}
	return nil
}

// EnqueueImageVariants enqueues a background job to generate image variants outside an existing transaction.
func (m *Manager) EnqueueImageVariants(ctx context.Context, imageID uuid.UUID) error {
	_, err := m.client.Insert(ctx, GenerateImageVariantsArgs{ImageID: imageID}, nil)
	if err != nil {
		return fmt.Errorf("enqueue image variants job: %w", err)
	}
	return nil
}

// EnqueueImageVariantsTx atomically enqueues a variant generation job inside tx.
func (m *Manager) EnqueueImageVariantsTx(ctx context.Context, tx pgx.Tx, imageID uuid.UUID) error {
	_, err := m.client.InsertTx(ctx, tx, GenerateImageVariantsArgs{ImageID: imageID}, nil)
	if err != nil {
		return fmt.Errorf("enqueue image variants job in tx: %w", err)
	}
	return nil
}

// EnqueueTagImage enqueues a background job to tag an image and extract its embedding.
func (m *Manager) EnqueueTagImage(ctx context.Context, imageID uuid.UUID) error {
	_, err := m.client.Insert(ctx, TagImageArgs{ImageID: imageID}, nil)
	if err != nil {
		return fmt.Errorf("enqueue tag image job: %w", err)
	}
	return nil
}

// EnqueueTagImageTx atomically enqueues a tagging job inside tx.
func (m *Manager) EnqueueTagImageTx(ctx context.Context, tx pgx.Tx, imageID uuid.UUID) error {
	_, err := m.client.InsertTx(ctx, tx, TagImageArgs{ImageID: imageID}, nil)
	if err != nil {
		return fmt.Errorf("enqueue tag image job in tx: %w", err)
	}
	return nil
}
