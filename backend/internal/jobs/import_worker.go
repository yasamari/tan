package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/importer"
	"github.com/yasamari/tan/backend/internal/importer/parser"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/settings"
)

const (
	QueueURLImport  = "url_import"
	KindImportMedia = "import_media"
)

// ImporterSettingsProvider supplies effective global importer settings.
type ImporterSettingsProvider interface {
	ImporterSettings() settings.ImporterSettings
}

// ImportedImageIngester ingests a downloaded image file and its normalized post/author metadata into tan.
type ImportedImageIngester interface {
	IngestImported(ctx context.Context, params media.IngestImportedParams) (*media.Image, error)
}

// ImportMediaArgs is the River job payload for running gallery-dl on a URL or periodic ImportSource.
type ImportMediaArgs struct {
	RunID           *uuid.UUID `json:"run_id,omitempty"`
	SourceID        *uuid.UUID `json:"source_id,omitempty"`
	Trigger         string     `json:"trigger"`
	TargetURL       string     `json:"target_url,omitempty"`
	SiteHint        string     `json:"site_hint,omitempty"`
	EnableRealCls   *bool      `json:"enable_real_cls,omitempty"`
	AbortAfterSkips *int       `json:"abort_after_skips,omitempty"`
	MaxItems        *int       `json:"max_items,omitempty"`
	CookieProfile   string     `json:"cookie_profile,omitempty"`
	Cursor          string     `json:"cursor,omitempty"`
	ForceReimport   bool       `json:"force_reimport,omitempty"`
}

// Kind implements river.JobArgs.
func (ImportMediaArgs) Kind() string {
	return KindImportMedia
}

// InsertOpts configures queue, retries, and deduplication for gallery-dl import jobs.
func (ImportMediaArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueURLImport,
		Priority:    3,
		MaxAttempts: 2,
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

// ImportMediaWorker executes gallery-dl, parses site sidecar JSONs, and ingests images into tan.
type ImportMediaWorker struct {
	river.WorkerDefaults[ImportMediaArgs]
	importRepo       db.ImportRepository
	runner           *importer.Runner
	parserRegistry   *parser.Registry
	ingester         ImportedImageIngester
	settingsProvider ImporterSettingsProvider
	cipher           *importer.CredentialCipher
	notifier         events.Notifier
	logger           *slog.Logger
}

// SetCredentialCipher attaches the AES-GCM cipher used to decrypt DB-stored site credentials.
func (w *ImportMediaWorker) SetCredentialCipher(cipher *importer.CredentialCipher) {
	w.cipher = cipher
}

// SetNotifier attaches an optional PostgreSQL event notifier for import progress SSE events.
func (w *ImportMediaWorker) SetNotifier(notifier events.Notifier) {
	w.notifier = notifier
}

// NewImportMediaWorker constructs an ImportMediaWorker.
func NewImportMediaWorker(
	importRepo db.ImportRepository,
	runner *importer.Runner,
	parserRegistry *parser.Registry,
	ingester ImportedImageIngester,
	settingsProvider ImporterSettingsProvider,
	logger *slog.Logger,
) *ImportMediaWorker {
	if parserRegistry == nil {
		parserRegistry = parser.DefaultRegistry()
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &ImportMediaWorker{
		importRepo:       importRepo,
		runner:           runner,
		parserRegistry:   parserRegistry,
		ingester:         ingester,
		settingsProvider: settingsProvider,
		logger:           logger,
	}
}

// Timeout bounds a single gallery-dl execution. Returns -1 (River infinite timeout) when
// RunTimeoutMinutes is 0; Runner still enforces a 30-minute idle/stall watchdog.
func (w *ImportMediaWorker) Timeout(*river.Job[ImportMediaArgs]) time.Duration {
	if w.settingsProvider != nil {
		mins := w.settingsProvider.ImporterSettings().Normalize().RunTimeoutMinutes
		if mins > 0 {
			return time.Duration(mins) * time.Minute
		}
		return -1
	}
	return -1
}

func (w *ImportMediaWorker) emitImportEvent(ctx context.Context, ev events.ImportEvent) {
	if w.notifier == nil {
		return
	}
	notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := w.notifier.NotifyImportEvent(notifyCtx, ev); err != nil {
		w.logger.Warn("failed to emit import event", "run_id", ev.RunID, "type", ev.Type, "error", err)
	}
}

func (w *ImportMediaWorker) Work(ctx context.Context, job *river.Job[ImportMediaArgs]) error {
	if w.importRepo == nil || w.runner == nil || w.ingester == nil {
		return errors.New("import worker dependencies are not configured")
	}

	impCfg := settings.DefaultImporterSettings()
	if w.settingsProvider != nil {
		impCfg = w.settingsProvider.ImporterSettings().Normalize()
	}
	if !impCfg.Enabled {
		return river.JobCancel(errors.New("url importer is disabled in settings"))
	}

	var src *db.ImportSource
	if job.Args.SourceID != nil && *job.Args.SourceID != uuid.Nil {
		loaded, err := w.importRepo.GetSourceByID(ctx, *job.Args.SourceID)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return river.JobCancel(fmt.Errorf("import source %s does not exist", *job.Args.SourceID))
			}
			return fmt.Errorf("load import source %s: %w", *job.Args.SourceID, err)
		}
		if job.Args.Trigger == db.ImportTriggerPeriodic && !loaded.Enabled {
			return river.JobCancel(fmt.Errorf("import source %s is disabled", loaded.ID))
		}
		src = loaded
	}

	targetURL := strings.TrimSpace(job.Args.TargetURL)
	siteHint := strings.ToLower(strings.TrimSpace(job.Args.SiteHint))
	enableRealCls := job.Args.EnableRealCls
	var abortAfterSkips int
	var maxItems int
	var cookieProfile string
	var extraOpts json.RawMessage
	var sleepMin, sleepMax, sleepReqMin, sleepReqMax *float64

	if src != nil {
		if targetURL == "" {
			targetURL = src.URL
		}
		if siteHint == "" {
			siteHint = src.Site
		}
		if enableRealCls == nil {
			enableRealCls = src.EnableRealCls
		}
		abortAfterSkips = src.AbortAfterSkips
		maxItems = src.MaxItemsPerRun
		if src.CookieProfile != nil {
			cookieProfile = *src.CookieProfile
		}
		extraOpts = src.ExtraOptions
		sleepMin = src.SleepMinSec
		sleepMax = src.SleepMaxSec
		sleepReqMin = src.SleepRequestMin
		sleepReqMax = src.SleepRequestMax
	} else {
		maxItems = impCfg.DefaultMaxItemsPerRun
		abortAfterSkips = 0 // manual URL imports default to downloading all pages unless explicitly specified
	}

	if siteHint == "" {
		siteHint = parser.DetectSiteFromURL(targetURL)
	}
	if job.Args.AbortAfterSkips != nil {
		abortAfterSkips = *job.Args.AbortAfterSkips
	}
	if job.Args.MaxItems != nil {
		maxItems = *job.Args.MaxItems
	}
	if strings.TrimSpace(job.Args.CookieProfile) != "" {
		cookieProfile = strings.TrimSpace(job.Args.CookieProfile)
	}

	if targetURL == "" {
		return river.JobCancel(errors.New("import target url is empty"))
	}

	// Load or create the import_runs record (enforcing at most one active run per periodic source).
	var run *db.ImportRun
	if job.Args.RunID != nil && *job.Args.RunID != uuid.Nil {
		existing, err := w.importRepo.GetRunByID(ctx, *job.Args.RunID)
		if err == nil {
			run = existing
		}
	} else if job.Args.SourceID != nil && *job.Args.SourceID != uuid.Nil {
		existing, err := w.importRepo.GetActiveRunBySourceID(ctx, *job.Args.SourceID)
		if err == nil {
			if existing.Status == db.ImportStatusRunning && (existing.RiverJobID == nil || *existing.RiverJobID != job.ID) {
				return river.JobCancel(fmt.Errorf("import source %s already has active run %s", *job.Args.SourceID, existing.ID))
			}
			run = existing
		}
	}
	now := time.Now().UTC()
	jobID := job.ID
	if run == nil {
		trigger := job.Args.Trigger
		if trigger == "" {
			trigger = db.ImportTriggerPeriodic
		}
		var sitePtr *string
		if siteHint != "" {
			s := siteHint
			sitePtr = &s
		}
		created, err := w.importRepo.CreateRun(ctx, &db.ImportRun{
			SourceID:      job.Args.SourceID,
			Trigger:       trigger,
			TargetURL:     targetURL,
			SiteHint:      sitePtr,
			EnableRealCls: enableRealCls,
			Status:        db.ImportStatusRunning,
			RiverJobID:    &jobID,
			StartedAt:     &now,
		})
		if err != nil {
			if errors.Is(err, db.ErrActiveImportRunExists) {
				return river.JobCancel(fmt.Errorf("import source %s already has an active run", *job.Args.SourceID))
			}
			return fmt.Errorf("create import run: %w", err)
		}
		run = created
	} else {
		run.Status = db.ImportStatusRunning
		run.RiverJobID = &jobID
		run.StartedAt = &now
		run.ErrorMessage = nil
		_ = w.importRepo.UpdateRun(ctx, run)
	}

	w.emitImportEvent(ctx, events.ImportEvent{
		Type:      events.EventImportStarted,
		RunID:     run.ID,
		SourceID:  run.SourceID,
		TargetURL: run.TargetURL,
	})

	resolvedCreds, err := w.loadResolvedCredentials(ctx)
	if err != nil {
		return fmt.Errorf("load import credentials: %w", err)
	}

	logWriter, logErr := w.runner.OpenRunLog(run.ID)
	if logErr != nil {
		w.logger.Warn("failed to open import run log file; continuing without file log", "run_id", run.ID, "error", logErr)
	}
	cursor := strings.TrimSpace(job.Args.Cursor)
	if logWriter != nil {
		defer func() { _ = logWriter.Close() }()
		if cursor != "" {
			logWriter.WriteLine("system", fmt.Sprintf("resuming gallery-dl from saved cursor (site=%s, url=%s, max_items=%d, abort_after_skips=%d)", siteHint, targetURL, maxItems, abortAfterSkips))
		} else {
			logWriter.WriteLine("system", fmt.Sprintf("starting gallery-dl (site=%s, url=%s, max_items=%d, abort_after_skips=%d)", siteHint, targetURL, maxItems, abortAfterSkips))
		}
	}

	runOpts := importer.RunOptions{
		TargetURL:       targetURL,
		SiteHint:        siteHint,
		AbortAfterSkips: abortAfterSkips,
		MaxItems:        maxItems,
		SleepMinSec:     sleepMin,
		SleepMaxSec:     sleepMax,
		SleepReqMinSec:  sleepReqMin,
		SleepReqMaxSec:  sleepReqMax,
		CookieProfile:   cookieProfile,
		Cursor:          cursor,
		ForceReimport:   job.Args.ForceReimport,
		ExtraOptions:    extraOpts,
		Credentials:     resolvedCreds,
		Settings:        impCfg,
		LogWriter:       logWriter,
	}

	importedCount := 0
	failedCount := 0
	discoveredCount := 0
	ingestSkippedCount := 0
	var firstIngestErr error

	out, runErr := w.runner.RunStreaming(ctx, runOpts, func(file importer.DownloadedFile) {
		if ctx.Err() != nil {
			return
		}
		discoveredCount++
		if err := w.ingestDownloadedFile(ctx, run, src, enableRealCls, file); err != nil {
			if errors.Is(err, media.ErrDuplicateImage) {
				ingestSkippedCount++
			} else {
				failedCount++
				if firstIngestErr == nil {
					firstIngestErr = err
				}
				logWriter.WriteLine("system", fmt.Sprintf("ingest failed for %s: %v", filepath.Base(file.ImagePath), err))
				w.logger.Warn("failed to ingest downloaded file", "run_id", run.ID, "file", filepath.Base(file.ImagePath), "error", err)
			}
		} else {
			importedCount++
		}
		w.emitImportEvent(ctx, events.ImportEvent{
			Type:            events.EventImportProgress,
			RunID:           run.ID,
			SourceID:        run.SourceID,
			TargetURL:       run.TargetURL,
			DiscoveredCount: discoveredCount,
			ImportedCount:   importedCount,
			SkippedCount:    ingestSkippedCount,
			FailedCount:     failedCount,
		})
	})
	if out != nil {
		defer out.Cleanup()
	}

	skippedCount := ingestSkippedCount
	abortedEarly := false
	var resumeCursor *string
	if out != nil {
		skippedCount += out.SkippedCount
		abortedEarly = out.AbortedEarly
		if c := strings.TrimSpace(out.ResumeCursor); c != "" {
			resumeCursor = &c
		}
	}

	finishedAt := time.Now().UTC()
	run.DiscoveredCount = discoveredCount
	run.ImportedCount = importedCount
	run.SkippedCount = skippedCount
	run.FailedCount = failedCount
	run.AbortedEarly = abortedEarly
	run.ResumeCursor = resumeCursor
	run.FinishedAt = &finishedAt

	var finalErr error
	wasCancelled := errors.Is(ctx.Err(), context.Canceled)
	switch {
	case wasCancelled:
		run.Status = db.ImportStatusCancelled
		run.ErrorMessage = nil
		finalErr = river.JobCancel(ctx.Err())
	case runErr != nil && importedCount == 0:
		run.Status = db.ImportStatusFailed
		msg := runErr.Error()
		run.ErrorMessage = &msg
		finalErr = runErr
	case runErr != nil || failedCount > 0:
		run.Status = db.ImportStatusPartial
		if runErr != nil {
			msg := runErr.Error()
			run.ErrorMessage = &msg
		} else if firstIngestErr != nil {
			msg := firstIngestErr.Error()
			run.ErrorMessage = &msg
		}
	default:
		run.Status = db.ImportStatusCompleted
	}

	if runErr != nil {
		logWriter.WriteLine("system", fmt.Sprintf("gallery-dl error: %v", runErr))
	}
	if resumeCursor != nil {
		logWriter.WriteLine("system", "captured resume cursor; this run can be resumed from the stopped position")
	}
	logWriter.WriteLine("system", fmt.Sprintf("finished (status=%s, imported=%d, skipped=%d, failed=%d, aborted_early=%v)", run.Status, importedCount, skippedCount, failedCount, abortedEarly))

	// Use WithoutCancel so status persistence still commits when the job context was cancelled.
	persistCtx, persistCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer persistCancel()
	_ = w.importRepo.UpdateRun(persistCtx, run)
	if src != nil {
		_ = w.importRepo.UpdateSourceLastRun(persistCtx, src.ID, finishedAt, run.Status, run.ErrorMessage)
	}

	if wasCancelled {
		w.emitImportEvent(persistCtx, events.ImportEvent{
			Type:            events.EventImportCompleted,
			RunID:           run.ID,
			SourceID:        run.SourceID,
			TargetURL:       run.TargetURL,
			DiscoveredCount: discoveredCount,
			ImportedCount:   importedCount,
			SkippedCount:    skippedCount,
			FailedCount:     failedCount,
		})
		return finalErr
	}

	if finalErr != nil {
		w.emitImportEvent(ctx, events.ImportEvent{
			Type:            events.EventImportFailed,
			RunID:           run.ID,
			SourceID:        run.SourceID,
			TargetURL:       run.TargetURL,
			DiscoveredCount: discoveredCount,
			ImportedCount:   importedCount,
			SkippedCount:    skippedCount,
			FailedCount:     failedCount,
			Error:           finalErr.Error(),
		})
		return finalErr
	}

	w.emitImportEvent(ctx, events.ImportEvent{
		Type:            events.EventImportCompleted,
		RunID:           run.ID,
		SourceID:        run.SourceID,
		TargetURL:       run.TargetURL,
		DiscoveredCount: discoveredCount,
		ImportedCount:   importedCount,
		SkippedCount:    skippedCount,
		FailedCount:     failedCount,
		AbortedEarly:    abortedEarly,
	})
	w.logger.Info(
		"import run finished",
		"run_id", run.ID,
		"source_id", run.SourceID,
		"status", run.Status,
		"imported", importedCount,
		"skipped", skippedCount,
		"failed", failedCount,
		"aborted_early", abortedEarly,
	)
	return nil
}

func (w *ImportMediaWorker) loadResolvedCredentials(ctx context.Context) ([]importer.ResolvedCredential, error) {
	stored, err := w.importRepo.ListCredentials(ctx)
	if err != nil {
		return nil, err
	}
	if len(stored) == 0 {
		return nil, nil
	}
	if w.cipher == nil {
		return nil, importer.ErrCredentialCipherUnavailable
	}
	out := make([]importer.ResolvedCredential, 0, len(stored))
	for _, c := range stored {
		payload, decErr := w.cipher.Decrypt(c.EncryptedPayload)
		if decErr != nil {
			w.logger.Warn("failed to decrypt stored import credential; skipping", "name", c.Name, "site", c.Site, "error", decErr)
			continue
		}
		out = append(out, importer.ResolvedCredential{
			Name:    c.Name,
			Site:    c.Site,
			Cookie:  payload.Cookie,
			Options: payload.Options,
		})
	}
	return out, nil
}

func (w *ImportMediaWorker) ingestDownloadedFile(
	ctx context.Context,
	run *db.ImportRun,
	src *db.ImportSource,
	enableRealCls *bool,
	file importer.DownloadedFile,
) error {
	var meta *parser.NormalizedMetadata
	if file.MetadataPath != "" {
		rawJSON, err := os.ReadFile(file.MetadataPath)
		if err != nil {
			w.logger.Warn("failed to read sidecar metadata json", "path", file.MetadataPath, "error", err)
		} else {
			parsed, parseErr := w.parserRegistry.Parse(rawJSON)
			if parseErr != nil {
				w.logger.Warn("failed to parse sidecar metadata json", "path", file.MetadataPath, "error", parseErr)
			} else {
				meta = parsed
			}
		}
	}

	f, err := os.Open(file.ImagePath)
	if err != nil {
		return fmt.Errorf("open downloaded image: %w", err)
	}
	defer func() { _ = f.Close() }()

	filename := filepath.Base(file.ImagePath)
	runID := run.ID
	params := media.IngestImportedParams{
		OriginalFilename: filename,
		Reader:           f,
		ImportRunID:      &runID,
		EnableRealCls:    enableRealCls,
	}
	if src != nil {
		sid := src.ID
		params.ImportSourceID = &sid
	}

	if meta != nil {
		if meta.Filename != "" {
			params.OriginalFilename = meta.Filename
		}
		pageIdx := meta.PageIndex
		params.PageIndex = &pageIdx
		if meta.MediaURL != "" {
			u := meta.MediaURL
			params.SourceMediaURL = &u
		}
		if meta.ArchiveKey != "" {
			params.ArchiveKey = meta.ArchiveKey
		}
		post := &db.Post{
			Site:        meta.Site,
			ExternalID:  meta.ExternalID,
			SourceURL:   meta.SourceURL,
			PostedAt:    meta.PostedAt,
			RawMetadata: meta.Raw,
		}
		if post.SourceURL == "" {
			post.SourceURL = run.TargetURL
		}
		if meta.Title != "" {
			t := meta.Title
			post.Title = &t
		}
		if meta.Caption != "" {
			c := meta.Caption
			post.Caption = &c
		}
		if meta.Author != nil {
			authorExtID := meta.Author.ID
			if authorExtID == "" {
				authorExtID = meta.Author.Handle
			}
			if authorExtID == "" {
				authorExtID = meta.Author.Name
			}
			if authorExtID != "" {
				author := &db.Author{
					Site:       meta.Site,
					ExternalID: authorExtID,
				}
				if meta.Author.Name != "" {
					v := meta.Author.Name
					author.Name = &v
				}
				if meta.Author.Handle != "" {
					v := meta.Author.Handle
					author.Handle = &v
				}
				if meta.Author.URL != "" {
					v := meta.Author.URL
					author.URL = &v
				}
				params.Author = author
			}
		}
		params.Post = post

		if len(meta.Tags) > 0 {
			tags := make([]db.PredictedTagInput, 0, len(meta.Tags))
			for _, mt := range meta.Tags {
				if mt.Category == db.TagCategoryArtist && params.PreferredArtistTag == "" {
					params.PreferredArtistTag = mt.Name
				}
				tags = append(tags, db.PredictedTagInput{
					Name:     mt.Name,
					Category: mt.Category,
				})
			}
			params.MetadataTags = tags
		}
	}

	_, err = w.ingester.IngestImported(ctx, params)
	return err
}
