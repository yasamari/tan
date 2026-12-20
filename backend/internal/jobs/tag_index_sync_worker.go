package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/settings"
	"github.com/yasamari/tan/backend/internal/tagindex"
)

const (
	QueueTagIndex    = "tag_index"
	KindSyncTagIndex = "sync_tag_index"
)

// SyncTagIndexArgs triggers downloading and importing danbooru-tag-index translations and search aliases.
type SyncTagIndexArgs struct {
	Force bool `json:"force,omitempty"`
}

// Kind implements river.JobArgs.
func (SyncTagIndexArgs) Kind() string {
	return KindSyncTagIndex
}

// InsertOpts configures queue, retries, and active-state deduplication for tag index synchronization.
func (SyncTagIndexArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueTagIndex,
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

// TagIndexSettingsProvider supplies the effective global tag index sync settings.
type TagIndexSettingsProvider interface {
	TagIndexSettings() settings.TagIndexSettings
}

// SyncTagIndexWorker downloads index_bundle.bin and atomically refreshes tag translations and aliases.
type SyncTagIndexWorker struct {
	river.WorkerDefaults[SyncTagIndexArgs]
	repo             db.TagIndexRepository
	fetcher          *tagindex.Fetcher
	settingsProvider TagIndexSettingsProvider
	logger           *slog.Logger
}

// NewSyncTagIndexWorker constructs a SyncTagIndexWorker.
func NewSyncTagIndexWorker(
	repo db.TagIndexRepository,
	fetcher *tagindex.Fetcher,
	settingsProvider TagIndexSettingsProvider,
	logger *slog.Logger,
) *SyncTagIndexWorker {
	if fetcher == nil {
		fetcher = tagindex.NewFetcher(nil)
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &SyncTagIndexWorker{
		repo:             repo,
		fetcher:          fetcher,
		settingsProvider: settingsProvider,
		logger:           logger,
	}
}

// Timeout bounds a single tag index bundle download and DB replacement.
func (w *SyncTagIndexWorker) Timeout(*river.Job[SyncTagIndexArgs]) time.Duration {
	return 10 * time.Minute
}

// Work fetches index_bundle.bin (skipping on HTTP 304 unless Force is true), parses DBIX v4,
// merges the optional Japanese supplement, and atomically replaces tag_translations and tag_search_aliases.
func (w *SyncTagIndexWorker) Work(ctx context.Context, job *river.Job[SyncTagIndexArgs]) error {
	if w.repo == nil {
		return errors.New("tag index repository is not configured")
	}

	cfg := settings.DefaultTagIndexSettings()
	if w.settingsProvider != nil {
		cfg = w.settingsProvider.TagIndexSettings().Normalize()
	}
	bundleURL := strings.TrimSpace(cfg.BundleURL)
	if bundleURL == "" {
		bundleURL = tagindex.DefaultBundleURL
	}
	supplementURL := strings.TrimSpace(cfg.JaSupplementURL)

	var etag, lastMod string
	if !job.Args.Force {
		state, err := w.repo.GetSyncState(ctx, bundleURL)
		if err != nil {
			return fmt.Errorf("load tag index sync state: %w", err)
		}
		if state != nil {
			etag = state.ETag
			lastMod = state.LastModified
		}
	}

	res, err := w.fetcher.Fetch(ctx, tagindex.FetchOptions{
		URL:          bundleURL,
		ETag:         etag,
		LastModified: lastMod,
		Force:        job.Args.Force,
	})
	if err != nil {
		return fmt.Errorf("fetch tag index bundle: %w", err)
	}
	if res.NotModified {
		w.logger.Info("tag index bundle not modified; skipping import", "job_id", job.ID, "url", bundleURL)
		return nil
	}

	parsed, err := tagindex.Parse(res.Data)
	if err != nil {
		return fmt.Errorf("parse tag index bundle: %w", err)
	}

	supplementAdded := 0
	if supplementURL != "" {
		suppRes, err := w.fetcher.Fetch(ctx, tagindex.FetchOptions{
			URL:   supplementURL,
			Force: true,
		})
		if err != nil {
			w.logger.Warn("failed to fetch ja supplement; continuing with bundle only", "url", supplementURL, "error", err)
		} else {
			n, err := tagindex.MergeJaSupplement(parsed, suppRes.Data)
			if err != nil {
				w.logger.Warn("failed to merge ja supplement; continuing with bundle only", "url", supplementURL, "error", err)
			} else {
				supplementAdded = n
			}
		}
	}

	translations := make([]db.TagTranslationRow, len(parsed.Translations))
	for i, tr := range parsed.Translations {
		translations[i] = db.TagTranslationRow{
			TagName: tr.TagName,
			Lang:    tr.Lang,
			Label:   tr.Label,
		}
	}
	aliases := make([]db.TagSearchAliasRow, len(parsed.Aliases))
	for i, al := range parsed.Aliases {
		aliases[i] = db.TagSearchAliasRow{
			TagName: al.TagName,
			Terms:   al.Terms,
		}
	}

	if err := w.repo.ReplaceTagIndex(ctx, db.ReplaceTagIndexParams{
		SourceURL:     bundleURL,
		ETag:          res.ETag,
		LastModified:  res.LastModified,
		BundleVersion: int(parsed.Header.Version),
		BuiltDate:     int(parsed.Header.BuiltDate),
		TagCount:      int(parsed.Header.NumTags),
		Translations:  translations,
		Aliases:       aliases,
	}); err != nil {
		return fmt.Errorf("persist tag index bundle: %w", err)
	}

	w.logger.Info(
		"tag index sync completed",
		"job_id", job.ID,
		"force", job.Args.Force,
		"url", bundleURL,
		"version", parsed.Header.Version,
		"built_date", parsed.Header.BuiltDate,
		"tags", parsed.Header.NumTags,
		"translations", len(translations),
		"supplement_added", supplementAdded,
		"aliases", len(aliases),
	)
	return nil
}
