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

	img, err := loadActiveImageForJob(ctx, w.repo, job.Args.ImageID)
	if err != nil {
		return err
	}

	attempt := jobAttempt(job)
	emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
		Type:        events.EventImageTaggingStarted,
		ImageID:     img.ID,
		ImportRunID: img.ImportRunID,
		Filename:    img.OriginalFilename,
		Attempt:     attempt,
	})
	defer func() {
		if retErr != nil && isTerminalRiverError(job, retErr) {
			emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
				Type:        events.EventImageTaggingFailed,
				ImageID:     img.ID,
				ImportRunID: img.ImportRunID,
				Filename:    img.OriginalFilename,
				Attempt:     attempt,
				Error:       retErr.Error(),
			})
		}
	}()

	previewReader, err := openPreviewVariantForJob(ctx, w.repo, w.store, img.ID)
	if err != nil {
		return err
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

	emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
		Type:        events.EventImageTaggingReady,
		ImageID:     img.ID,
		ImportRunID: img.ImportRunID,
		Filename:    img.OriginalFilename,
		Attempt:     attempt,
		TagCount:    len(tagInputs),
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
