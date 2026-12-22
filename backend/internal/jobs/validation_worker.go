package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/classifier"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/settings"
	"github.com/yasamari/tan/backend/internal/storage"
)

const (
	QueueImageValidation = "image_validation"
	KindValidateImage    = "validate_image"
)

// ValidationSettingsProvider supplies the effective global validation settings.
type ValidationSettingsProvider interface {
	ValidationSettings() settings.ValidationSettings
}

// ValidateImageArgs is the River job payload for running pre-stage validation (anime_real_cls + anime_classification).
type ValidateImageArgs struct {
	ImageID        uuid.UUID `json:"image_id"`
	EnqueueTagging bool      `json:"enqueue_tagging,omitempty"`
}

// Kind implements river.JobArgs.
func (ValidateImageArgs) Kind() string {
	return KindValidateImage
}

// InsertOpts configures queue, retries, and active-state deduplication for image validation.
func (ValidateImageArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueImageValidation,
		Priority:    1,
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

// ValidateImageWorker runs anime_real_cls (when enabled) followed by anime_classification.
// Rejected images are moved to trash and downstream tagging is skipped; passed or overridden
// images persist their classification tag and proceed to PixAI Tagger atomically.
type ValidateImageWorker struct {
	river.WorkerDefaults[ValidateImageArgs]
	repo             db.ImageRepository
	tagRepo          db.TagRepository
	validationRepo   db.ValidationRepository
	tx               db.Transactor
	store            storage.Store
	pipeline         classifier.Pipeline
	settingsProvider ValidationSettingsProvider
	tagEnqueuer      TagJobEnqueuer
	notifier         events.Notifier
	logger           *slog.Logger
}

// SetNotifier attaches an optional PostgreSQL event notifier for validation progress events.
func (w *ValidateImageWorker) SetNotifier(notifier events.Notifier) {
	w.notifier = notifier
}

// SetTransactor attaches a Transactor so validation persistence, trashing, and downstream enqueue commit atomically.
func (w *ValidateImageWorker) SetTransactor(tx db.Transactor) {
	w.tx = tx
}

// NewValidateImageWorker constructs a ValidateImageWorker.
func NewValidateImageWorker(
	repo db.ImageRepository,
	tagRepo db.TagRepository,
	validationRepo db.ValidationRepository,
	store storage.Store,
	pipeline classifier.Pipeline,
	settingsProvider ValidationSettingsProvider,
	tagEnqueuer TagJobEnqueuer,
	logger *slog.Logger,
) *ValidateImageWorker {
	if logger == nil {
		logger = slog.Default()
	}
	return &ValidateImageWorker{
		repo:             repo,
		tagRepo:          tagRepo,
		validationRepo:   validationRepo,
		store:            store,
		pipeline:         pipeline,
		settingsProvider: settingsProvider,
		tagEnqueuer:      tagEnqueuer,
		logger:           logger,
	}
}

// Timeout allows enough time for initial Hugging Face model download plus inference.
func (w *ValidateImageWorker) Timeout(*river.Job[ValidateImageArgs]) time.Duration {
	return 15 * time.Minute
}

func (w *ValidateImageWorker) Work(ctx context.Context, job *river.Job[ValidateImageArgs]) (retErr error) {
	img, err := loadActiveImageForJob(ctx, w.repo, job.Args.ImageID)
	if err != nil {
		return err
	}

	valCfg := settings.DefaultValidationSettings()
	if w.settingsProvider != nil {
		valCfg = w.settingsProvider.ValidationSettings().Normalize()
	}

	// If both pre-stage classifiers are globally disabled, proceed straight to tagging.
	if !valCfg.RealCls.Enabled && !valCfg.Classification.Enabled {
		return w.maybeEnqueueTagging(ctx, img.ID, job.Args.EnqueueTagging)
	}
	if w.pipeline == nil {
		return errors.New("classifier pipeline is not configured")
	}

	attempt := jobAttempt(job)
	emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
		Type:        events.EventImageValidationStarted,
		ImageID:     img.ID,
		ImportRunID: img.ImportRunID,
		Filename:    img.OriginalFilename,
		Attempt:     attempt,
	})
	defer func() {
		if retErr != nil && isTerminalRiverError(job, retErr) {
			emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
				Type:        events.EventImageValidationFailed,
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
	decoded, decErr := imaging.DecodeWebP(previewReader)
	_ = previewReader.Close()
	if decErr != nil {
		return fmt.Errorf("decode preview image %s: %w", img.ID, decErr)
	}

	isManualUpload := img.ImportRunID == nil && img.ImportSourceID == nil

	record := &db.ImageValidation{
		ImageID:     img.ID,
		ClsScores:   json.RawMessage("{}"),
		Decision:    db.ValidationDecisionPassed,
		EvaluatedAt: time.Now().UTC(),
	}

	runTx := func(ctx context.Context, fn func(context.Context) error) error {
		if w.tx != nil {
			return w.tx.RunInTx(ctx, fn)
		}
		return fn(ctx)
	}

	// Stage 1: anime_real_cls (enabled by default unless overridden on the import/source or disabled globally)
	if valCfg.ShouldRunRealCls(img.EnableRealCls, isManualUpload) {
		realRes, err := w.pipeline.ClassifyReal(ctx, decoded)
		if err != nil {
			return fmt.Errorf("run anime_real_cls for %s: %w", img.ID, err)
		}
		modelID := realRes.ModelID
		topLabel := realRes.TopLabel
		realScore := realRes.Scores["real"]
		record.RealClsModelID = &modelID
		record.RealClsLabel = &topLabel
		record.RealClsScore = &realScore

		if !img.ValidationOverride && float64(realScore) >= valCfg.RealCls.RealThreshold {
			record.Decision = db.ValidationDecisionRejectedReal
			if err := runTx(ctx, func(ctx context.Context) error {
				if w.validationRepo != nil {
					if err := w.validationRepo.UpsertImageValidation(ctx, record); err != nil {
						return fmt.Errorf("save real_cls rejection for %s: %w", img.ID, err)
					}
				}
				if err := w.repo.TrashImageWithReason(ctx, img.ID, db.DeletedReasonValidationReal); err != nil && !errors.Is(err, db.ErrNotFound) {
					return fmt.Errorf("trash real_cls rejected image %s: %w", img.ID, err)
				}
				return nil
			}); err != nil {
				return err
			}
			emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
				Type:        events.EventImageValidationRejected,
				ImageID:     img.ID,
				ImportRunID: img.ImportRunID,
				Filename:    img.OriginalFilename,
				Attempt:     attempt,
				Reason:      db.DeletedReasonValidationReal,
				Score:       &realScore,
				Trashed:     true,
			})
			w.logger.Info("image rejected by anime_real_cls and moved to trash", "image_id", img.ID, "real_score", realScore)
			return nil
		}
	}

	// Stage 2: anime_classification (runs on all images passing Stage 1)
	var clsLabel string
	var clsTagInput *db.PredictedTagInput
	if valCfg.Classification.Enabled {
		clsRes, err := w.pipeline.ClassifyAnime(ctx, decoded)
		if err != nil {
			return fmt.Errorf("run anime_classification for %s: %w", img.ID, err)
		}
		modelID := clsRes.ModelID
		clsLabel = clsRes.TopLabel
		topScore := clsRes.TopScore
		scoresRaw, _ := json.Marshal(clsRes.Scores)
		if len(scoresRaw) == 0 {
			scoresRaw = json.RawMessage("{}")
		}

		record.ClsModelID = &modelID
		record.ClsLabel = &clsLabel
		record.ClsScore = &topScore
		record.ClsScores = scoresRaw

		notPaintingScore := clsRes.Scores["not_painting"]
		if !img.ValidationOverride && float64(notPaintingScore) >= valCfg.Classification.NotPaintingThreshold {
			record.Decision = db.ValidationDecisionRejectedNotPainting
			if err := runTx(ctx, func(ctx context.Context) error {
				if w.validationRepo != nil {
					if err := w.validationRepo.UpsertImageValidation(ctx, record); err != nil {
						return fmt.Errorf("save not_painting rejection for %s: %w", img.ID, err)
					}
				}
				if err := w.repo.TrashImageWithReason(ctx, img.ID, db.DeletedReasonValidationNotPainting); err != nil && !errors.Is(err, db.ErrNotFound) {
					return fmt.Errorf("trash not_painting rejected image %s: %w", img.ID, err)
				}
				return nil
			}); err != nil {
				return err
			}
			emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
				Type:           events.EventImageValidationRejected,
				ImageID:        img.ID,
				ImportRunID:    img.ImportRunID,
				Filename:       img.OriginalFilename,
				Attempt:        attempt,
				Classification: clsLabel,
				Reason:         db.DeletedReasonValidationNotPainting,
				Score:          &notPaintingScore,
				Trashed:        true,
			})
			w.logger.Info("image rejected by anime_classification (not_painting) and moved to trash", "image_id", img.ID, "not_painting_score", notPaintingScore)
			return nil
		}

		if clsLabel != "" {
			tagCategory := valCfg.Classification.TagCategory
			if !db.IsValidTagCategory(tagCategory) {
				tagCategory = db.TagCategoryMeta
			}
			clsTagInput = &db.PredictedTagInput{
				Name:       valCfg.Classification.TagPrefix + clsLabel,
				Category:   tagCategory,
				Confidence: topScore,
			}
		}
	}

	// Atomically persist classification tag, validation result, and downstream tagging job.
	if err := runTx(ctx, func(ctx context.Context) error {
		if clsTagInput != nil && w.tagRepo != nil {
			if err := w.tagRepo.SaveSourceTags(ctx, img.ID, db.TagSourceClassifier, []db.PredictedTagInput{*clsTagInput}); err != nil {
				return fmt.Errorf("save classification tag for %s: %w", img.ID, err)
			}
		}
		if w.validationRepo != nil {
			if err := w.validationRepo.UpsertImageValidation(ctx, record); err != nil {
				return fmt.Errorf("save validation result for %s: %w", img.ID, err)
			}
		}
		return w.maybeEnqueueTagging(ctx, img.ID, job.Args.EnqueueTagging)
	}); err != nil {
		return err
	}

	emitImageLifecycleEvent(ctx, w.notifier, w.logger, events.ImageEvent{
		Type:           events.EventImageValidationPassed,
		ImageID:        img.ID,
		ImportRunID:    img.ImportRunID,
		Filename:       img.OriginalFilename,
		Attempt:        attempt,
		Classification: clsLabel,
	})
	w.logger.Info("validated image", "image_id", img.ID, "classification", clsLabel, "override", img.ValidationOverride)
	return nil
}

func (w *ValidateImageWorker) maybeEnqueueTagging(ctx context.Context, imageID uuid.UUID, forceEnqueue bool) error {
	if w.tagEnqueuer == nil {
		return nil
	}
	if !forceEnqueue && w.tagRepo != nil {
		hasEmbedding, err := w.tagRepo.HasImageEmbedding(ctx, imageID)
		if err != nil {
			return fmt.Errorf("check image embedding for %s: %w", imageID, err)
		}
		if hasEmbedding {
			return nil
		}
	}
	if err := w.tagEnqueuer.EnqueueTagImage(ctx, imageID); err != nil {
		return fmt.Errorf("enqueue tag image job for %s: %w", imageID, err)
	}
	return nil
}
