package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/db"
)

const (
	QueueVectorIndex        = "vector_index"
	KindMaintainVectorIndex = "maintain_vector_index"
)

// MaintainVectorIndexArgs triggers VectorChord index inspection and optional concurrent reindexing.
type MaintainVectorIndexArgs struct {
	Force bool `json:"force,omitempty"`
}

// Kind implements river.JobArgs.
func (MaintainVectorIndexArgs) Kind() string {
	return KindMaintainVectorIndex
}

// InsertOpts configures queue, retries, and active-state deduplication for vector index maintenance.
func (MaintainVectorIndexArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueVectorIndex,
		MaxAttempts: 3,
		UniqueOpts: river.UniqueOpts{
			ByArgs: true,
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStatePending,
				rivertype.JobStateRunning,
				rivertype.JobStateRetryable,
				rivertype.JobStateScheduled,
			},
		},
	}
}

// MaintainVectorIndexWorker checks VectorChord index health/growth and reindexes when required.
type MaintainVectorIndexWorker struct {
	river.WorkerDefaults[MaintainVectorIndexArgs]
	repo   db.VectorIndexRepository
	logger *slog.Logger
}

// NewMaintainVectorIndexWorker constructs a MaintainVectorIndexWorker.
func NewMaintainVectorIndexWorker(repo db.VectorIndexRepository, logger *slog.Logger) *MaintainVectorIndexWorker {
	if logger == nil {
		logger = slog.Default()
	}
	return &MaintainVectorIndexWorker{
		repo:   repo,
		logger: logger,
	}
}

// Timeout bounds a VectorChord concurrent index rebuild.
func (w *MaintainVectorIndexWorker) Timeout(*river.Job[MaintainVectorIndexArgs]) time.Duration {
	return 2 * time.Hour
}

// Work evaluates the VectorChord index state and rebuilds it concurrently when needed or forced.
func (w *MaintainVectorIndexWorker) Work(ctx context.Context, job *river.Job[MaintainVectorIndexArgs]) error {
	if w.repo == nil {
		return errors.New("vector index repository is not configured")
	}

	res, err := w.repo.MaintainVectorIndex(ctx, job.Args.Force)
	if err != nil {
		return fmt.Errorf("maintain vector index (force=%v): %w", job.Args.Force, err)
	}

	var rows int64
	var lists []int
	if res.Status != nil {
		rows = res.Status.CurrentRowCount
		lists = res.Status.Lists
	}
	w.logger.Info(
		"vector index maintenance completed",
		"job_id", job.ID,
		"force", job.Args.Force,
		"rebuilt", res.Rebuilt,
		"reason", res.Reason,
		"rows", rows,
		"lists", lists,
	)
	return nil
}
