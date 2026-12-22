package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/storage"
)

// emitImageLifecycleEvent publishes an image lifecycle SSE event with a bounded detached context.
func emitImageLifecycleEvent(ctx context.Context, notifier events.Notifier, logger *slog.Logger, ev events.ImageEvent) {
	if notifier == nil {
		return
	}
	notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := notifier.NotifyImageEvent(notifyCtx, ev); err != nil && logger != nil {
		logger.Warn("failed to emit image lifecycle event", "image_id", ev.ImageID, "type", ev.Type, "error", err)
	}
}

// isTerminalRiverError reports whether err will end the River job without further retries.
func isTerminalRiverError[T river.JobArgs](job *river.Job[T], err error) bool {
	if err == nil {
		return false
	}
	var cancelErr *river.JobCancelError
	if errors.As(err, &cancelErr) {
		return true
	}
	return job != nil && job.JobRow != nil && job.MaxAttempts > 0 && job.Attempt >= job.MaxAttempts
}

// loadActiveImageForJob fetches an image row and cancels the job if the image was deleted or trashed.
func loadActiveImageForJob(ctx context.Context, repo db.ImageRepository, imageID uuid.UUID) (*db.Image, error) {
	img, err := repo.GetImageByID(ctx, imageID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, river.JobCancel(fmt.Errorf("image %s does not exist: %w", imageID, err))
		}
		return nil, fmt.Errorf("load image %s: %w", imageID, err)
	}
	if img.DeletedAt != nil {
		return nil, river.JobCancel(fmt.Errorf("image %s is in trash", img.ID))
	}
	return img, nil
}

// openPreviewVariantForJob loads and opens the preview variant blob for downstream ML workers.
func openPreviewVariantForJob(ctx context.Context, repo db.ImageRepository, store storage.Store, imageID uuid.UUID) (io.ReadSeekCloser, error) {
	preview, err := repo.GetImageVariant(ctx, imageID, db.VariantKindPreview)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, fmt.Errorf("preview variant not yet available for image %s: %w", imageID, err)
		}
		return nil, fmt.Errorf("load preview variant for %s: %w", imageID, err)
	}

	previewReader, err := store.Open(preview.StoragePath)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidStoragePath) {
			return nil, river.JobCancel(fmt.Errorf("invalid preview storage path %q: %w", preview.StoragePath, err))
		}
		return nil, fmt.Errorf("open preview variant for %s: %w", imageID, err)
	}
	return previewReader, nil
}

func jobAttempt[T river.JobArgs](job *river.Job[T]) int {
	if job != nil && job.JobRow != nil {
		return job.Attempt
	}
	return 0
}
