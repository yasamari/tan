package jobs

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"go.n16f.net/thumbhash"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
)

const (
	QueueImageVariants        = "image_variants"
	KindGenerateImageVariants = "generate_image_variants"
)

// TagJobEnqueuer enqueues automatic tagging jobs for processed images.
type TagJobEnqueuer interface {
	EnqueueTagImage(ctx context.Context, imageID uuid.UUID) error
}

// ValidationJobEnqueuer enqueues pre-stage validation/classification jobs for processed images.
type ValidationJobEnqueuer interface {
	EnqueueValidateImage(ctx context.Context, imageID uuid.UUID, enqueueTagging bool) error
}

// GenerateImageVariantsArgs is the River job payload for generating WebP thumbnail and preview variants.
type GenerateImageVariantsArgs struct {
	ImageID uuid.UUID `json:"image_id"`
}

// Kind implements river.JobArgs.
func (GenerateImageVariantsArgs) Kind() string {
	return KindGenerateImageVariants
}

// InsertOpts configures queue, retries, and active-state deduplication for image variant generation.
func (GenerateImageVariantsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueImageVariants,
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

// GenerateImageVariantsWorker produces WebP thumbnail and preview variants for uploaded images.
type GenerateImageVariantsWorker struct {
	river.WorkerDefaults[GenerateImageVariantsArgs]
	repo               db.ImageRepository
	tagRepo            db.TagRepository
	tagEnqueuer        TagJobEnqueuer
	validationEnqueuer ValidationJobEnqueuer
	store              storage.Store
	processor          imaging.Processor
	notifier           events.Notifier
	logger             *slog.Logger
}

// SetNotifier attaches an optional PostgreSQL event notifier for variant progress events.
func (w *GenerateImageVariantsWorker) SetNotifier(notifier events.Notifier) {
	w.notifier = notifier
}

// SetValidationEnqueuer routes post-variant processing through pre-stage validation before tagging.
func (w *GenerateImageVariantsWorker) SetValidationEnqueuer(enqueuer ValidationJobEnqueuer) {
	w.validationEnqueuer = enqueuer
}

// NewGenerateImageVariantsWorker constructs a GenerateImageVariantsWorker.
func NewGenerateImageVariantsWorker(
	repo db.ImageRepository,
	store storage.Store,
	processor imaging.Processor,
	tagRepo db.TagRepository,
	tagEnqueuer TagJobEnqueuer,
	logger *slog.Logger,
) *GenerateImageVariantsWorker {
	if logger == nil {
		logger = slog.Default()
	}
	if processor == nil {
		processor = imaging.NewVipsProcessor(logger)
	}
	return &GenerateImageVariantsWorker{
		repo:        repo,
		tagRepo:     tagRepo,
		tagEnqueuer: tagEnqueuer,
		store:       store,
		processor:   processor,
		logger:      logger,
	}
}

// Timeout bounds a single image variant generation run.
func (w *GenerateImageVariantsWorker) Timeout(*river.Job[GenerateImageVariantsArgs]) time.Duration {
	return 2 * time.Minute
}

// Work loads the original image, renders all configured WebP variants atomically,
// upserts corresponding image_variants rows in PostgreSQL, and enqueues tagging if missing.
func (w *GenerateImageVariantsWorker) Work(ctx context.Context, job *river.Job[GenerateImageVariantsArgs]) (retErr error) {
	img, err := loadActiveImageForJob(ctx, w.repo, job.Args.ImageID)
	if err != nil {
		return err
	}

	attempt := jobAttempt(job)
	emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
		Type:        events.EventImageVariantsStarted,
		ImageID:     img.ID,
		ImportRunID: img.ImportRunID,
		Filename:    img.OriginalFilename,
		Attempt:     attempt,
	})
	defer func() {
		if retErr != nil && isTerminalRiverError(job, retErr) {
			emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
				Type:        events.EventImageVariantsFailed,
				ImageID:     img.ID,
				ImportRunID: img.ImportRunID,
				Filename:    img.OriginalFilename,
				Attempt:     attempt,
				Error:       retErr.Error(),
			})
		}
	}()

	specs := imaging.DefaultVariantSpecs()
	hasPreview := false
	hasThumbHash := false
	var thumbKey, previewKey string
	for _, spec := range specs {
		if err := ctx.Err(); err != nil {
			return err
		}

		variant, err := w.generateVariant(img, spec)
		if err != nil {
			return err
		}
		if err := w.repo.UpsertImageVariant(ctx, variant); err != nil {
			if _, checkErr := w.repo.GetImageVariant(ctx, img.ID, string(spec.Kind)); errors.Is(checkErr, db.ErrNotFound) {
				_ = w.store.Delete(variant.StoragePath)
			}
			return fmt.Errorf("upsert %s variant row for %s: %w", spec.Kind, img.ID, err)
		}
		switch spec.Kind {
		case imaging.VariantKindThumbnail:
			thumbKey = variant.StoragePath
		case imaging.VariantKindPreview:
			hasPreview = true
			previewKey = variant.StoragePath
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	hashKey := thumbKey
	if hashKey == "" {
		hashKey = previewKey
	}
	if hashKey != "" {
		if err := w.updateThumbHash(ctx, img.ID, hashKey); err != nil {
			return err
		}
		hasThumbHash = true
	}

	if hasPreview && w.tagRepo != nil {
		hasEmbedding, err := w.tagRepo.HasImageEmbedding(ctx, img.ID)
		if err != nil {
			return fmt.Errorf("check image embedding for %s: %w", img.ID, err)
		}
		if !hasEmbedding {
			if w.validationEnqueuer != nil {
				if err := w.validationEnqueuer.EnqueueValidateImage(ctx, img.ID, true); err != nil {
					return fmt.Errorf("enqueue validate image job for %s: %w", img.ID, err)
				}
			} else if err := w.enqueueTagging(ctx, img.ID); err != nil {
				return fmt.Errorf("enqueue tag image job for %s: %w", img.ID, err)
			}
		}
	}

	emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
		Type:         events.EventImageVariantsReady,
		ImageID:      img.ID,
		ImportRunID:  img.ImportRunID,
		Filename:     img.OriginalFilename,
		Attempt:      attempt,
		HasThumbHash: hasThumbHash,
	})

	w.logger.Info("generated image variants", "image_id", img.ID, "job_id", job.ID, "variants", len(specs))
	return nil
}

func (w *GenerateImageVariantsWorker) generateVariant(
	img *db.Image,
	spec imaging.VariantSpec,
) (*db.ImageVariant, error) {
	key, err := imaging.VariantKey(spec.Kind, img.SHA256)
	if err != nil {
		return nil, fmt.Errorf("build %s variant key for %s: %w", spec.Kind, img.ID, err)
	}

	src, err := w.store.Open(img.StoragePath)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidStoragePath) {
			return nil, river.JobCancel(fmt.Errorf("invalid image storage path %q: %w", img.StoragePath, err))
		}
		return nil, fmt.Errorf("open original %q for %s: %w", img.StoragePath, img.ID, err)
	}
	defer func() { _ = src.Close() }()

	staged, err := w.store.Stage()
	if err != nil {
		return nil, fmt.Errorf("stage %s variant for %s: %w", spec.Kind, img.ID, err)
	}
	defer staged.Discard()

	meta, err := w.processor.GenerateWebPVariant(src, staged, spec)
	if err != nil {
		if errors.Is(err, imaging.ErrInvalidImage) {
			return nil, river.JobCancel(fmt.Errorf("generate %s variant for %s: %w", spec.Kind, img.ID, err))
		}
		return nil, fmt.Errorf("generate %s variant for %s: %w", spec.Kind, img.ID, err)
	}

	sizeBytes, err := staged.Commit(key)
	if err != nil {
		return nil, fmt.Errorf("commit %s variant for %s: %w", spec.Kind, img.ID, err)
	}

	variantID, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("generate variant id: %w", err)
	}
	now := time.Now().UTC()
	specVersion := spec.SpecVersion
	if specVersion <= 0 {
		specVersion = imaging.CurrentVariantSpecVersion
	}
	return &db.ImageVariant{
		ID:          variantID,
		ImageID:     img.ID,
		Kind:        string(spec.Kind),
		SpecVersion: specVersion,
		StoragePath: key,
		MimeType:    imaging.VariantMimeType,
		SizeBytes:   sizeBytes,
		Width:       meta.Width,
		Height:      meta.Height,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

func (w *GenerateImageVariantsWorker) updateThumbHash(ctx context.Context, imageID uuid.UUID, key string) error {
	r, err := w.store.Open(key)
	if err != nil {
		return fmt.Errorf("open %s for thumbhash %s: %w", key, imageID, err)
	}
	defer func() { _ = r.Close() }()

	decoded, err := imaging.DecodeWebP(r)
	if err != nil {
		return fmt.Errorf("decode webp for thumbhash %s: %w", imageID, err)
	}
	thumbHash := base64.StdEncoding.EncodeToString(thumbhash.EncodeImage(decoded))
	if err := w.repo.UpdateImageThumbHash(ctx, imageID, thumbHash); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return river.JobCancel(fmt.Errorf("image %s does not exist: %w", imageID, err))
		}
		return fmt.Errorf("update thumbhash for %s: %w", imageID, err)
	}
	return nil
}

func (w *GenerateImageVariantsWorker) enqueueTagging(ctx context.Context, imageID uuid.UUID) error {
	if w.tagEnqueuer == nil {
		return errors.New("tag job enqueuer is not configured")
	}
	return w.tagEnqueuer.EnqueueTagImage(ctx, imageID)
}
