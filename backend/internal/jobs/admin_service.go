package jobs

import (
	"database/sql"
	"log/slog"

	"github.com/riverqueue/river"
	"github.com/uptrace/bun"

	"github.com/yasamari/tan/backend/internal/db"
)

// AdminService exposes task-centric inspection and control over River jobs.
type AdminService struct {
	client          *river.Client[*sql.Tx]
	bunDB           *bun.DB
	imageRepo       db.ImageRepository
	vectorIndexRepo db.VectorIndexRepository
	tagIndexRepo    db.TagIndexRepository
	importRepo      db.ImportRepository
	logger          *slog.Logger
}

// SetImportRepository attaches an optional ImportRepository for triggering periodic import sources from AdminService.
func (m *AdminService) SetImportRepository(repo db.ImportRepository) {
	m.importRepo = repo
}

// NewAdminService constructs an AdminService using the insert-only River client from enqueuer.
func NewAdminService(
	enqueuer *JobEnqueuer,
	handle *db.Handle,
	imageRepo db.ImageRepository,
	vectorIndexRepo db.VectorIndexRepository,
	tagIndexRepo db.TagIndexRepository,
	logger *slog.Logger,
) *AdminService {
	if logger == nil {
		logger = slog.Default()
	}
	return &AdminService{
		client:          enqueuer.client,
		bunDB:           handle.Bun,
		imageRepo:       imageRepo,
		vectorIndexRepo: vectorIndexRepo,
		tagIndexRepo:    tagIndexRepo,
		logger:          logger,
	}
}
