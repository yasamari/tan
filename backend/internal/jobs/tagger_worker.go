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
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/tagger"
)

const (
	QueueImageTagging = "image_tagging"
	KindTagImage      = "tag_image"
)

// TagImageArgs is the River job payload for running the Danbooru tagger and embedding extractor.
type TagImageArgs struct {
	ImageID uuid.UUID `json:"image_id"`
}

// Kind implements river.JobArgs.
func (TagImageArgs) Kind() string {
	return KindTagImage
}

// InsertOpts configures queue, retries, and active-state deduplication for image tagging.
func (TagImageArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueImageTagging,
		Priority:    2,
		MaxAttempts: 5,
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

// TagImageWorker runs the configured tagger on preview variants and saves tags + embeddings.
type TagImageWorker struct {
	river.WorkerDefaults[TagImageArgs]
	repo    db.ImageRepository
	tagRepo db.TagRepository
	store    storage.Store
	tagger   tagger.Tagger
	notifier events.Notifier
	logger   *slog.Logger
}

// SetNotifier attaches an optional PostgreSQL event notifier for tagging progress events.
func (w *TagImageWorker) SetNotifier(notifier events.Notifier) {
	w.notifier = notifier
}

func (w *TagImageWorker) emitEvent(ctx context.Context, ev events.ImageEvent) {
	if w.notifier == nil {
		return
	}
	notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := w.notifier.NotifyImageEvent(notifyCtx, ev); err != nil {
		w.logger.Warn("failed to emit image tagging event", "image_id", ev.ImageID, "type", ev.Type, "error", err)
	}
}

func isTerminalTagJobError(job *river.Job[TagImageArgs], err error) bool {
	if err == nil {
		return false
	}
	var cancelErr *river.JobCancelError
	if errors.As(err, &cancelErr) {
		return true
	}
	return job != nil && job.MaxAttempts > 0 && job.Attempt >= job.MaxAttempts
}

// NewTagImageWorker constructs a TagImageWorker.
func NewTagImageWorker(
	repo db.ImageRepository,
	tagRepo db.TagRepository,
	store storage.Store,
	taggerSvc tagger.Tagger,
	logger *slog.Logger,
) *TagImageWorker {
	if logger == nil {
		logger = slog.Default()
	}
	return &TagImageWorker{
		repo:    repo,
		tagRepo: tagRepo,
		store:   store,
		tagger:  taggerSvc,
		logger:  logger,
	}
}

// Timeout allows enough time for initial Hugging Face model download plus inference.
func (w *TagImageWorker) Timeout(*river.Job[TagImageArgs]) time.Duration {
	return 30 * time.Minute
}

// Work loads the image's preview variant, runs tagger inference, and persists tags + embedding
// while preserving any manual tag additions or removals.
func (w *TagImageWorker) Work(ctx context.Context, job *river.Job[TagImageArgs]) (retErr error) {
	if w.tagger == nil {
		return errors.New("tagger service is not configured")
	}

	img, err := w.repo.GetImageByID(ctx, job.Args.ImageID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return river.JobCancel(fmt.Errorf("image %s does not exist: %w", job.Args.ImageID, err))
		}
		return fmt.Errorf("load image %s: %w", job.Args.ImageID, err)
	}

	w.emitEvent(ctx, events.ImageEvent{
		Type:     events.EventImageTaggingStarted,
		ImageID:  img.ID,
		Filename: img.OriginalFilename,
		Attempt:  job.Attempt,
	})
	defer func() {
		if retErr != nil && isTerminalTagJobError(job, retErr) {
			w.emitEvent(ctx, events.ImageEvent{
				Type:     events.EventImageTaggingFailed,
				ImageID:  img.ID,
				Filename: img.OriginalFilename,
				Attempt:  job.Attempt,
				Error:    retErr.Error(),
			})
		}
	}()

	preview, err := w.repo.GetImageVariant(ctx, img.ID, db.VariantKindPreview)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return fmt.Errorf("preview variant not yet available for image %s: %w", img.ID, err)
		}
		return fmt.Errorf("load preview variant for %s: %w", img.ID, err)
	}

	previewReader, err := w.store.Open(preview.StoragePath)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidStoragePath) {
			return river.JobCancel(fmt.Errorf("invalid preview storage path %q: %w", preview.StoragePath, err))
		}
		return fmt.Errorf("open preview variant for %s: %w", img.ID, err)
	}
	defer func() { _ = previewReader.Close() }()

	res, err := w.tagger.TagImage(ctx, previewReader)
	if err != nil {
		return fmt.Errorf("tag preview image %s: %w", img.ID, err)
	}

	tagInputs := make([]db.PredictedTagInput, 0, len(res.Tags))
	for _, pt := range res.Tags {
		tagInputs = append(tagInputs, db.PredictedTagInput{
			Name:       pt.Name,
			Category:   pt.Category,
			Confidence: pt.Confidence,
		})
	}

	modelID := res.ModelID
	if modelID == "" {
		modelID = w.tagger.ModelID()
	}

	if err := w.tagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID:   img.ID,
		ModelID:   modelID,
		Tags:      tagInputs,
		Embedding: res.Embedding,
	}); err != nil {
		return fmt.Errorf("save tagging result for %s: %w", img.ID, err)
	}

	w.emitEvent(ctx, events.ImageEvent{
		Type:     events.EventImageTaggingReady,
		ImageID:  img.ID,
		Filename: img.OriginalFilename,
		Attempt:  job.Attempt,
		TagCount: len(tagInputs),
	})

	w.logger.Info(
		"tagged image",
		"image_id", img.ID,
		"job_id", job.ID,
		"model_id", modelID,
		"tag_count", len(tagInputs),
		"embed_dim", len(res.Embedding),
	)
	return nil
}
