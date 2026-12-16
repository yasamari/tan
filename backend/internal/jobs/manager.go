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
	client        *river.Client[pgx.Tx]
	pool          *pgxpool.Pool
	imageRepo     db.ImageRepository
	cfg           config.Config
	logger        *slog.Logger
	workerEnabled bool

	mu      sync.Mutex
	started bool
}

// NewManager initializes a River client using riverpgxv5.
// When cfg.EnableImageVariantWorker is false, the client operates in insert/admin-only mode
// without registering queues or starting worker loops.
func NewManager(
	cfg config.Config,
	pool *pgxpool.Pool,
	imageRepo db.ImageRepository,
	variantWorker *GenerateImageVariantsWorker,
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

	if variantWorker != nil {
		workers := river.NewWorkers()
		river.AddWorker(workers, variantWorker)
		riverCfg.Workers = workers
	} else {
		riverCfg.SkipUnknownJobCheck = true
	}

	if cfg.EnableImageVariantWorker {
		riverCfg.Queues = map[string]river.QueueConfig{
			QueueImageVariants: {MaxWorkers: cfg.ImageVariantWorkerConcurrency},
		}
	}

	client, err := river.NewClient(riverpgxv5.New(pool), riverCfg)
	if err != nil {
		return nil, fmt.Errorf("create river client: %w", err)
	}

	return &Manager{
		client:        client,
		pool:          pool,
		imageRepo:     imageRepo,
		cfg:           cfg,
		logger:        logger,
		workerEnabled: cfg.EnableImageVariantWorker,
	}, nil
}

// Shutdown implements do.ShutdownerWithContextAndError.
func (m *Manager) Shutdown(ctx context.Context) error {
	return m.Stop(ctx)
}

// Start launches background queue processing when the image variant worker feature is enabled.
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
	m.logger.Info("river worker started", "queue", QueueImageVariants, "concurrency", m.cfg.ImageVariantWorkerConcurrency)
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
