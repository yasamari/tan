package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
)

const (
	KindBulkEnqueueTask        = "bulk_enqueue_task"
	defaultBulkEnqueuePageSize = 500
)

// BulkEnqueueTaskArgs is the River job payload for paging target images and enqueueing per-image jobs.
type BulkEnqueueTaskArgs struct {
	TaskID string `json:"task_id"`
	Scope  string `json:"scope"`
}

// Kind implements river.JobArgs.
func (BulkEnqueueTaskArgs) Kind() string {
	return KindBulkEnqueueTask
}

// InsertOpts configures priority, retries, and active-state uniqueness for bulk enqueue dispatch jobs.
func (BulkEnqueueTaskArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Priority:    1,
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

type batchJobInserter interface {
	InsertMany(ctx context.Context, params []river.InsertManyParams) ([]*rivertype.JobInsertResult, error)
}

// BulkEnqueueTaskWorker paginates target images in keyset batches and enqueues per-image River jobs.
type BulkEnqueueTaskWorker struct {
	river.WorkerDefaults[BulkEnqueueTaskArgs]
	imageRepo      db.ImageRepository
	tagRepo        db.TagRepository
	validationRepo db.ValidationRepository
	inserter       batchJobInserter
	pageSize       int
	logger         *slog.Logger
}

// SetValidationRepository attaches an optional ValidationRepository for bulk validation tasks.
func (w *BulkEnqueueTaskWorker) SetValidationRepository(repo db.ValidationRepository) {
	w.validationRepo = repo
}

// NewBulkEnqueueTaskWorker constructs a BulkEnqueueTaskWorker.
func NewBulkEnqueueTaskWorker(
	imageRepo db.ImageRepository,
	tagRepo db.TagRepository,
	inserter batchJobInserter,
	logger *slog.Logger,
) *BulkEnqueueTaskWorker {
	if logger == nil {
		logger = slog.Default()
	}
	return &BulkEnqueueTaskWorker{
		imageRepo: imageRepo,
		tagRepo:   tagRepo,
		inserter:  inserter,
		pageSize:  defaultBulkEnqueuePageSize,
		logger:    logger,
	}
}

// Timeout bounds a full-library bulk enqueue run.
func (w *BulkEnqueueTaskWorker) Timeout(*river.Job[BulkEnqueueTaskArgs]) time.Duration {
	return 30 * time.Minute
}

// Work fetches target image IDs in keyset pages and inserts per-image jobs in batches.
func (w *BulkEnqueueTaskWorker) Work(ctx context.Context, job *river.Job[BulkEnqueueTaskArgs]) error {
	if job.Args.Scope != RunScopeMissing && job.Args.Scope != RunScopeAll {
		return river.JobCancel(fmt.Errorf("invalid bulk enqueue scope %q", job.Args.Scope))
	}

	inserter := w.inserter
	if inserter == nil {
		return errors.New("job inserter is not configured")
	}

	var (
		fetch    func(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
		makeArgs func(id uuid.UUID) river.JobArgs
	)

	switch job.Args.TaskID {
	case TaskImageVariants:
		if w.imageRepo == nil {
			return errors.New("image repository is unavailable")
		}
		specs := imaging.DefaultVariantSpecs()
		kinds := make([]string, 0, len(specs))
		for _, spec := range specs {
			kinds = append(kinds, string(spec.Kind))
		}
		if job.Args.Scope == RunScopeMissing {
			fetch = func(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
				return w.imageRepo.ListImageIDsMissingVariants(ctx, kinds, imaging.CurrentVariantSpecVersion, afterID, limit)
			}
		} else {
			fetch = func(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
				return w.imageRepo.ListAllImageIDs(ctx, afterID, limit)
			}
		}
		makeArgs = func(id uuid.UUID) river.JobArgs {
			return GenerateImageVariantsArgs{ImageID: id}
		}

	case TaskImageValidation:
		if w.validationRepo == nil {
			return errors.New("validation repository is unavailable")
		}
		if job.Args.Scope == RunScopeMissing {
			fetch = func(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
				return w.validationRepo.ListImageIDsMissingValidation(ctx, afterID, limit)
			}
		} else {
			fetch = func(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
				return w.validationRepo.ListImageIDsWithPreviewForValidation(ctx, afterID, limit)
			}
		}
		makeArgs = func(id uuid.UUID) river.JobArgs {
			return ValidateImageArgs{ImageID: id, EnqueueTagging: job.Args.Scope == RunScopeMissing}
		}

	case TaskImageTagging:
		if w.tagRepo == nil {
			return errors.New("tag repository is unavailable")
		}
		if job.Args.Scope == RunScopeMissing {
			fetch = func(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
				return w.tagRepo.ListImageIDsMissingTagging(ctx, afterID, limit)
			}
		} else {
			fetch = func(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
				return w.tagRepo.ListImageIDsWithPreview(ctx, afterID, limit)
			}
		}
		makeArgs = func(id uuid.UUID) river.JobArgs {
			return TagImageArgs{ImageID: id}
		}

	default:
		return river.JobCancel(fmt.Errorf("unsupported bulk enqueue task %q", job.Args.TaskID))
	}

	pageSize := w.pageSize
	if pageSize <= 0 {
		pageSize = defaultBulkEnqueuePageSize
	}

	var (
		afterID  *uuid.UUID
		enqueued int
		skipped  int
	)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		ids, err := fetch(ctx, afterID, pageSize)
		if err != nil {
			return fmt.Errorf("list target image ids for %s (%s): %w", job.Args.TaskID, job.Args.Scope, err)
		}
		if len(ids) == 0 {
			break
		}

		batch := make([]river.InsertManyParams, 0, len(ids))
		for _, id := range ids {
			batch = append(batch, river.InsertManyParams{
				Args: makeArgs(id),
			})
		}
		results, err := inserter.InsertMany(ctx, batch)
		if err != nil {
			return fmt.Errorf("enqueue %s (%s) batch: %w", job.Args.TaskID, job.Args.Scope, err)
		}
		for _, res := range results {
			if res.UniqueSkippedAsDuplicate {
				skipped++
			} else {
				enqueued++
			}
		}

		if len(ids) < pageSize {
			break
		}
		last := ids[len(ids)-1]
		afterID = &last
	}

	w.logger.Info(
		"bulk enqueue task completed",
		"job_id", job.ID,
		"task_id", job.Args.TaskID,
		"scope", job.Args.Scope,
		"enqueued", enqueued,
		"skipped_duplicates", skipped,
	)
	return nil
}
