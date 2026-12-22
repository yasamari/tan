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
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/settings"
	"github.com/yasamari/tan/backend/internal/storage"
)

const (
	QueueTrashPurge = "trash_purge"
	KindPurgeTrash  = "purge_trash"
)

// TrashPurgeSettingsProvider supplies the effective trash auto-purge settings.
type TrashPurgeSettingsProvider interface {
	TrashSettings() settings.TrashSettings
}

// PurgeTrashArgs is the River job payload for periodically purging expired trashed images.
type PurgeTrashArgs struct{}

// Kind implements river.JobArgs.
func (PurgeTrashArgs) Kind() string {
	return KindPurgeTrash
}

// InsertOpts configures queue, retries, and active-state deduplication for trash auto-purge.
func (PurgeTrashArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueTrashPurge,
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

// PurgeTrashWorker periodically purges trashed images past their retention TTL and drains deleted_blobs.
type PurgeTrashWorker struct {
	river.WorkerDefaults[PurgeTrashArgs]
	repo             db.ImageRepository
	store            storage.Store
	settingsProvider TrashPurgeSettingsProvider
	logger           *slog.Logger
}

// NewPurgeTrashWorker constructs a PurgeTrashWorker.
func NewPurgeTrashWorker(
	repo db.ImageRepository,
	store storage.Store,
	settingsProvider TrashPurgeSettingsProvider,
	logger *slog.Logger,
) *PurgeTrashWorker {
	if logger == nil {
		logger = slog.Default()
	}
	return &PurgeTrashWorker{
		repo:             repo,
		store:            store,
		settingsProvider: settingsProvider,
		logger:           logger,
	}
}

// Timeout bounds a single trash auto-purge sweep.
func (w *PurgeTrashWorker) Timeout(*river.Job[PurgeTrashArgs]) time.Duration {
	return 30 * time.Minute
}

func (w *PurgeTrashWorker) Work(ctx context.Context, job *river.Job[PurgeTrashArgs]) error {
	if w.repo == nil || w.store == nil {
		return errors.New("trash purge dependencies are not configured")
	}

	cfg := settings.DefaultTrashSettings()
	if w.settingsProvider != nil {
		cfg = w.settingsProvider.TrashSettings().Normalize()
	}

	if cfg.AutoPurgeEnabled {
		cutoff := time.Now().UTC().Add(-time.Duration(cfg.RetentionDays) * 24 * time.Hour)
		onlyAuto := cfg.Scope != settings.TrashPurgeScopeAll
		deleted, paths, err := w.repo.PurgeExpiredTrash(ctx, cutoff, onlyAuto)
		if err != nil {
			return fmt.Errorf("purge expired trash (cutoff=%s, only_auto=%v): %w", cutoff.Format(time.RFC3339), onlyAuto, err)
		}
		media.DeleteAndAckBlobs(ctx, w.repo, w.store, paths, w.logger)
		if deleted > 0 {
			w.logger.Info(
				"purged expired trashed images",
				"job_id", job.ID,
				"deleted", deleted,
				"retention_days", cfg.RetentionDays,
				"scope", cfg.Scope,
			)
		}
	}

	// Always drain any pending deleted_blobs outbox rows from prior interrupted purges.
	media.DrainDeletedBlobs(ctx, w.repo, w.store, w.logger)

	return nil
}
