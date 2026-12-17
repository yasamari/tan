package jobs

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"go.n16f.net/thumbhash"

	"github.com/yasamari/tan/backend/internal/db"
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
	repo        db.ImageRepository
	tagRepo     db.TagRepository
	tagEnqueuer TagJobEnqueuer
	store       storage.Store
	processor   imaging.Processor
	logger      *slog.Logger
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
func (w *GenerateImageVariantsWorker) Work(ctx context.Context, job *river.Job[GenerateImageVariantsArgs]) error {
	img, err := w.repo.GetImageByID(ctx, job.Args.ImageID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return river.JobCancel(fmt.Errorf("image %s does not exist: %w", job.Args.ImageID, err))
		}
		return fmt.Errorf("load image %s: %w", job.Args.ImageID, err)
	}

	srcPath, err := w.store.ResolvePath(img.StoragePath)
	if err != nil {
		return river.JobCancel(fmt.Errorf("invalid image storage path %q: %w", img.StoragePath, err))
	}

	specs := imaging.DefaultVariantSpecs()
	hasPreview := false
	var thumbPath string
	var previewPath string
	for _, spec := range specs {
		if err := ctx.Err(); err != nil {
			return err
		}

		var meta *imaging.Metadata
		relPath, sizeBytes, err := w.store.SaveVariant(spec.Kind, img.SHA256, img.ID, ".webp", func(tmpPath string) error {
			var genErr error
			meta, genErr = w.processor.GenerateWebPVariant(srcPath, tmpPath, spec)
			return genErr
		})
		if err != nil {
			if errors.Is(err, imaging.ErrInvalidImage) {
				return river.JobCancel(fmt.Errorf("generate %s variant for %s: %w", spec.Kind, img.ID, err))
			}
			return fmt.Errorf("generate %s variant for %s: %w", spec.Kind, img.ID, err)
		}

		variantID, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generate variant id: %w", err)
		}

		now := time.Now().UTC()
		variant := &db.ImageVariant{
			ID:          variantID,
			ImageID:     img.ID,
			Kind:        spec.Kind,
			StoragePath: relPath,
			MimeType:    "image/webp",
			SizeBytes:   sizeBytes,
			Width:       meta.Width,
			Height:      meta.Height,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := w.repo.UpsertImageVariant(ctx, variant); err != nil {
			return fmt.Errorf("upsert %s variant row for %s: %w", spec.Kind, img.ID, err)
		}
		if spec.Kind == db.VariantKindThumbnail {
			resolved, resolveErr := w.store.ResolvePath(relPath)
			if resolveErr != nil {
				return fmt.Errorf("resolve thumbnail variant path %q: %w", relPath, resolveErr)
			}
			thumbPath = resolved
		}
		if spec.Kind == db.VariantKindPreview {
			hasPreview = true
			if resolved, resolveErr := w.store.ResolvePath(relPath); resolveErr == nil {
				previewPath = resolved
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	hashSourcePath := thumbPath
	if hashSourcePath == "" {
		hashSourcePath = previewPath
	}
	if hashSourcePath != "" {
		decoded, err := imaging.DecodeWebPFile(hashSourcePath)
		if err != nil {
			return fmt.Errorf("decode webp for thumbhash %s: %w", img.ID, err)
		}
		thumbHash := base64.StdEncoding.EncodeToString(thumbhash.EncodeImage(decoded))
		if err := w.repo.UpdateImageThumbHash(ctx, img.ID, thumbHash); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return river.JobCancel(fmt.Errorf("image %s does not exist: %w", img.ID, err))
			}
			return fmt.Errorf("update thumbhash for %s: %w", img.ID, err)
		}
	}

	if hasPreview && w.tagRepo != nil {
		hasEmbedding, err := w.tagRepo.HasImageEmbedding(ctx, img.ID)
		if err != nil {
			return fmt.Errorf("check image embedding for %s: %w", img.ID, err)
		}
		if !hasEmbedding {
			if err := w.enqueueTagging(ctx, img.ID); err != nil {
				return fmt.Errorf("enqueue tag image job for %s: %w", img.ID, err)
			}
		}
	}

	w.logger.Info("generated image variants", "image_id", img.ID, "job_id", job.ID, "variants", len(specs))
	return nil
}

func (w *GenerateImageVariantsWorker) enqueueTagging(ctx context.Context, imageID uuid.UUID) error {
	if w.tagEnqueuer != nil {
		return w.tagEnqueuer.EnqueueTagImage(ctx, imageID)
	}
	client, err := river.ClientFromContextSafely[pgx.Tx](ctx)
	if err != nil {
		// No River client in context (e.g. direct test invocation without mock enqueuer).
		return nil
	}
	_, err = client.Insert(ctx, TagImageArgs{ImageID: imageID}, nil)
	return err
}
