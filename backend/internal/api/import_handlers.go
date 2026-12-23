package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/importer"
)

type ImportSourceResponse struct {
	ID              string         `json:"id" format:"uuid"`
	Name            string         `json:"name"`
	Site            string         `json:"site"`
	URL             string         `json:"url"`
	Enabled         bool           `json:"enabled"`
	IntervalMinutes int            `json:"interval_minutes"`
	AbortAfterSkips int            `json:"abort_after_skips"`
	MaxItemsPerRun  int            `json:"max_items_per_run"`
	SleepMinSec     *float64       `json:"sleep_min_sec,omitempty" nullable:"true"`
	SleepMaxSec     *float64       `json:"sleep_max_sec,omitempty" nullable:"true"`
	SleepRequestMin *float64       `json:"sleep_request_min,omitempty" nullable:"true"`
	SleepRequestMax *float64       `json:"sleep_request_max,omitempty" nullable:"true"`
	CookieProfile   *string        `json:"cookie_profile,omitempty" nullable:"true"`
	EnableRealCls   *bool          `json:"enable_real_cls,omitempty" nullable:"true"`
	ExtraOptions    map[string]any `json:"extra_options,omitempty"`
	LastRunAt       *time.Time     `json:"last_run_at,omitempty"`
	LastStatus      *string        `json:"last_status,omitempty"`
	LastError       *string        `json:"last_error,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

type ImportRunResponse struct {
	ID               string     `json:"id" format:"uuid"`
	SourceID         *string    `json:"source_id,omitempty"`
	ResumedFromRunID *string    `json:"resumed_from_run_id,omitempty"`
	Trigger          string     `json:"trigger"`
	TargetURL        string     `json:"target_url"`
	SiteHint         *string    `json:"site_hint,omitempty"`
	EnableRealCls    *bool      `json:"enable_real_cls,omitempty"`
	Status           string     `json:"status"`
	RiverJobID       *int64     `json:"river_job_id,omitempty"`
	DiscoveredCount  int        `json:"discovered_count"`
	ImportedCount    int        `json:"imported_count"`
	SkippedCount     int        `json:"skipped_count"`
	FailedCount      int        `json:"failed_count"`
	AbortedEarly     bool       `json:"aborted_early"`
	CanResume        bool       `json:"can_resume"`
	ErrorMessage     *string    `json:"error_message,omitempty"`
	StartedAt        *time.Time `json:"started_at,omitempty"`
	FinishedAt       *time.Time `json:"finished_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

type SubmitURLImportInput struct {
	Body struct {
		URL           string `json:"url" minLength:"1" doc:"Target URL to import via gallery-dl"`
		EnableRealCls *bool  `json:"enable_real_cls,omitempty" nullable:"true" doc:"Optional override for anime_real_cls (null uses global default)"`
		MaxItems      *int   `json:"max_items,omitempty" nullable:"true" minimum:"0" doc:"Optional maximum images to download (0 = unlimited)"`
		CookieProfile string `json:"cookie_profile,omitempty" doc:"Optional logical cookie profile name"`
		ForceReimport bool   `json:"force_reimport,omitempty" doc:"Bypass gallery-dl archive deduplication for this run"`
	}
}

type ImportRunOutput struct {
	Body ImportRunResponse
}

type ListImportRunsInput struct {
	SourceID string `query:"source_id" doc:"Optional periodic source ID filter"`
	Limit    int    `query:"limit" minimum:"1" maximum:"200" default:"50" doc:"Maximum runs to return"`
}

type ListImportRunsOutput struct {
	Body struct {
		Items []ImportRunResponse `json:"items" nullable:"false"`
	}
}

type ListImportSourcesOutput struct {
	Body struct {
		Items            []ImportSourceResponse `json:"items" nullable:"false"`
		CookieProfiles   []string               `json:"cookie_profiles" nullable:"false"`
		ConfiguredTokens []string               `json:"configured_tokens" nullable:"false"`
	}
}

type UpsertImportSourceBody struct {
	Name            string         `json:"name" minLength:"1" maxLength:"120" doc:"Display label for this periodic source"`
	Site            string         `json:"site,omitempty" doc:"Source site key (auto-detected from URL when empty)"`
	URL             string         `json:"url" minLength:"1" doc:"Target gallery/bookmark URL"`
	Enabled         bool           `json:"enabled" doc:"Whether periodic import is active"`
	IntervalMinutes int            `json:"interval_minutes" minimum:"5" doc:"Polling interval in minutes"`
	AbortAfterSkips int            `json:"abort_after_skips" minimum:"0" doc:"Stop early after N consecutive already-archived files (0 disables early abort)"`
	MaxItemsPerRun  int            `json:"max_items_per_run" minimum:"0" doc:"Maximum images to fetch per run (0 = unlimited)"`
	SleepMinSec     *float64       `json:"sleep_min_sec,omitempty" nullable:"true"`
	SleepMaxSec     *float64       `json:"sleep_max_sec,omitempty" nullable:"true"`
	SleepRequestMin *float64       `json:"sleep_request_min,omitempty" nullable:"true"`
	SleepRequestMax *float64       `json:"sleep_request_max,omitempty" nullable:"true"`
	CookieProfile   *string        `json:"cookie_profile,omitempty" nullable:"true"`
	EnableRealCls   *bool          `json:"enable_real_cls,omitempty" nullable:"true" doc:"Per-source anime_real_cls override (null inherits global default)"`
	ExtraOptions    map[string]any `json:"extra_options,omitempty"`
}

type CreateImportSourceInput struct {
	Body UpsertImportSourceBody
}

type UpdateImportSourceInput struct {
	ID   string `path:"id" format:"uuid" doc:"Import source ID"`
	Body UpsertImportSourceBody
}

type ImportRunIDInput struct {
	ID string `path:"id" format:"uuid" doc:"Import run ID"`
}

type ResumeImportRunInput struct {
	ID   string `path:"id" format:"uuid" doc:"Import run ID to resume from"`
	Body struct {
		MaxItems *int `json:"max_items,omitempty" nullable:"true" minimum:"0" doc:"Optional one-time max items override for the resumed run (0 = unlimited)"`
	}
}

type GetImportRunLogInput struct {
	ID     string `path:"id" format:"uuid" doc:"Import run ID"`
	Offset int64  `query:"offset" default:"-1" minimum:"-1" doc:"Byte offset to read from (-1 returns the tail of the log)"`
	Limit  int    `query:"limit" default:"65536" minimum:"1024" maximum:"262144" doc:"Maximum bytes to return"`
}

type ImportRunLogResponse struct {
	RunID      string `json:"run_id" format:"uuid"`
	Status     string `json:"status"`
	Content    string `json:"content"`
	Offset     int64  `json:"offset"`
	NextOffset int64  `json:"next_offset"`
	TotalBytes int64  `json:"total_bytes"`
	Truncated  bool   `json:"truncated"`
	HasMore    bool   `json:"has_more"`
	Exists     bool   `json:"exists"`
}

type ImportRunLogOutput struct {
	Body ImportRunLogResponse
}

type ImportSourceIDInput struct {
	ID string `path:"id" format:"uuid" doc:"Import source ID"`
}

type RunImportSourceInput struct {
	ID   string `path:"id" format:"uuid" doc:"Import source ID"`
	Body struct {
		AbortAfterSkips *int `json:"abort_after_skips,omitempty" nullable:"true" minimum:"0" doc:"Optional one-time override for early abort skips (0 disables abort)"`
		MaxItems        *int `json:"max_items,omitempty" nullable:"true" minimum:"0" doc:"Optional one-time max items override"`
	}
}

// ImportCredentialResponse exposes non-secret metadata for a stored site credential profile.
type ImportCredentialResponse struct {
	ID         string    `json:"id" format:"uuid"`
	Name       string    `json:"name"`
	Site       string    `json:"site"`
	HasCookie  bool      `json:"has_cookie"`
	OptionKeys []string  `json:"option_keys" nullable:"false"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type ListImportCredentialsOutput struct {
	Body struct {
		Items []ImportCredentialResponse `json:"items" nullable:"false"`
	}
}

type UpsertImportCredentialInput struct {
	Body struct {
		Name         string            `json:"name" minLength:"1" maxLength:"64" doc:"Logical profile name (defaults to site key for standard setups)"`
		Site         string            `json:"site" minLength:"1" maxLength:"64" doc:"gallery-dl extractor site key (lowercase)"`
		Cookie       *string           `json:"cookie,omitempty" nullable:"true" doc:"Netscape cookies.txt content (omit or null to keep existing)"`
		ClearCookie  bool              `json:"clear_cookie,omitempty" doc:"Set true to remove the stored cookie from this profile"`
		Options      map[string]string `json:"options,omitempty" doc:"Extractor option key-value secrets (empty value removes that key)"`
		ClearOptions bool              `json:"clear_options,omitempty" doc:"Set true to remove all stored extractor options from this profile"`
	}
}

type ImportCredentialOutput struct {
	Body ImportCredentialResponse
}

type ImportCredentialIDInput struct {
	ID string `path:"id" format:"uuid" doc:"Import credential ID"`
}

type ImportSourceOutput struct {
	Body ImportSourceResponse
}

func registerImportRoutes(
	authed *huma.Group,
	admin *huma.Group,
	importSvc ImportService,
	logger *slog.Logger,
) {
	ensureSvc := func() error {
		if importSvc == nil {
			return huma.Error503ServiceUnavailable("URL import service is not configured")
		}
		return nil
	}

	huma.Register(authed, huma.Operation{
		OperationID:   "submitUrlImport",
		Method:        http.MethodPost,
		Path:          "/imports/url",
		Summary:       "Import images from URL",
		Description:   "Queues a background gallery-dl job to download and ingest images from the given URL.",
		Tags:          []string{"Imports"},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, input *SubmitURLImportInput) (*ImportRunOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		run, err := importSvc.SubmitURL(ctx, importer.SubmitURLInput{
			URL:           input.Body.URL,
			EnableRealCls: input.Body.EnableRealCls,
			MaxItems:      input.Body.MaxItems,
			CookieProfile: input.Body.CookieProfile,
			ForceReimport: input.Body.ForceReimport,
		})
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		return &ImportRunOutput{Body: toImportRunResponse(*run)}, nil
	})

	huma.Register(authed, huma.Operation{
		OperationID: "listImportRuns",
		Method:      http.MethodGet,
		Path:        "/imports/runs",
		Summary:     "List URL import runs",
		Description: "Returns recent manual URL import and periodic source import runs.",
		Tags:        []string{"Imports"},
	}, func(ctx context.Context, input *ListImportRunsInput) (*ListImportRunsOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		var sourceID *uuid.UUID
		if input.SourceID != "" {
			parsed, err := parseUUIDPathParam(input.SourceID, "query.source_id")
			if err != nil {
				return nil, err
			}
			sourceID = &parsed
		}
		runs, err := importSvc.ListRuns(ctx, sourceID, input.Limit)
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		items := make([]ImportRunResponse, 0, len(runs))
		for _, r := range runs {
			items = append(items, toImportRunResponse(r))
		}
		out := &ListImportRunsOutput{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(authed, huma.Operation{
		OperationID: "getImportRunLog",
		Method:      http.MethodGet,
		Path:        "/imports/runs/{id}/log",
		Summary:     "Read gallery-dl log for an import run",
		Description: "Returns the tail or an incremental byte range of the gallery-dl execution log for the specified import run.",
		Tags:        []string{"Imports"},
	}, func(ctx context.Context, input *GetImportRunLogInput) (*ImportRunLogOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		id, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		var offset *int64
		if input.Offset >= 0 {
			o := input.Offset
			offset = &o
		}
		res, err := importSvc.GetRunLog(ctx, id, offset, input.Limit)
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		return &ImportRunLogOutput{
			Body: ImportRunLogResponse{
				RunID:      res.RunID.String(),
				Status:     res.Status,
				Content:    res.Chunk.Content,
				Offset:     res.Chunk.Offset,
				NextOffset: res.Chunk.NextOffset,
				TotalBytes: res.Chunk.TotalBytes,
				Truncated:  res.Chunk.Truncated,
				HasMore:    res.Chunk.HasMore,
				Exists:     res.Chunk.Exists,
			},
		}, nil
	})

	huma.Register(authed, huma.Operation{
		OperationID: "cancelImportRun",
		Method:      http.MethodPost,
		Path:        "/imports/runs/{id}/cancel",
		Summary:     "Cancel active import run",
		Description: "Cancels a queued or running URL import job and terminates any active download process.",
		Tags:        []string{"Imports"},
	}, func(ctx context.Context, input *ImportRunIDInput) (*ImportRunOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		id, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		run, err := importSvc.CancelRun(ctx, id)
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		return &ImportRunOutput{Body: toImportRunResponse(*run)}, nil
	})

	huma.Register(authed, huma.Operation{
		OperationID:   "resumeImportRun",
		Method:        http.MethodPost,
		Path:          "/imports/runs/{id}/resume",
		Summary:       "Resume interrupted import run",
		Description:   "Creates and queues a new gallery-dl import run continuing from the saved cursor of a previous interrupted or failed run.",
		Tags:          []string{"Imports"},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, input *ResumeImportRunInput) (*ImportRunOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		id, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		run, err := importSvc.ResumeRun(ctx, id, input.Body.MaxItems)
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		return &ImportRunOutput{Body: toImportRunResponse(*run)}, nil
	})

	huma.Register(admin, huma.Operation{
		OperationID: "listImportSources",
		Method:      http.MethodGet,
		Path:        "/import-sources",
		Summary:     "List periodic import sources",
		Description: "Lists configured gallery-dl periodic import sources and available cookie profiles.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, _ *struct{}) (*ListImportSourcesOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		sources, err := importSvc.ListSources(ctx)
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		items := make([]ImportSourceResponse, 0, len(sources))
		for _, src := range sources {
			items = append(items, toImportSourceResponse(src))
		}
		out := &ListImportSourcesOutput{}
		out.Body.Items = items
		out.Body.CookieProfiles = importSvc.CookieProfiles(ctx)
		out.Body.ConfiguredTokens = importSvc.ConfiguredTokens(ctx)
		return out, nil
	})

	huma.Register(admin, huma.Operation{
		OperationID: "listImportCredentials",
		Method:      http.MethodGet,
		Path:        "/import-credentials",
		Summary:     "List stored site credentials",
		Description: "Lists metadata for encrypted gallery-dl site credential profiles without exposing secret values.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, _ *struct{}) (*ListImportCredentialsOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		creds, err := importSvc.ListCredentials(ctx)
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		items := make([]ImportCredentialResponse, 0, len(creds))
		for _, c := range creds {
			items = append(items, toImportCredentialResponse(c))
		}
		out := &ListImportCredentialsOutput{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(admin, huma.Operation{
		OperationID: "upsertImportCredential",
		Method:      http.MethodPut,
		Path:        "/import-credentials",
		Summary:     "Save site credentials",
		Description: "Encrypts and stores a Netscape cookie and/or extractor credential options for a site.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, input *UpsertImportCredentialInput) (*ImportCredentialOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		saved, err := importSvc.UpsertCredential(ctx, importer.CredentialInput{
			Name:         input.Body.Name,
			Site:         input.Body.Site,
			Cookie:       input.Body.Cookie,
			ClearCookie:  input.Body.ClearCookie,
			Options:      input.Body.Options,
			ClearOptions: input.Body.ClearOptions,
		})
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		return &ImportCredentialOutput{Body: toImportCredentialResponse(*saved)}, nil
	})

	huma.Register(admin, huma.Operation{
		OperationID:   "deleteImportCredential",
		Method:        http.MethodDelete,
		Path:          "/import-credentials/{id}",
		Summary:       "Delete site credentials",
		Description:   "Removes a stored site credential profile from the database.",
		Tags:          []string{"Admin"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *ImportCredentialIDInput) (*struct{}, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		id, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		if err := importSvc.DeleteCredential(ctx, id); err != nil {
			return nil, mapImportError(logger, err)
		}
		return nil, nil
	})

	huma.Register(admin, huma.Operation{
		OperationID:   "createImportSource",
		Method:        http.MethodPost,
		Path:          "/import-sources",
		Summary:       "Create periodic import source",
		Description:   "Creates a new gallery-dl periodic import source and reconciles River Periodic Jobs.",
		Tags:          []string{"Admin"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *CreateImportSourceInput) (*ImportSourceOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		created, err := importSvc.CreateSource(ctx, toSourceInput(input.Body))
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		return &ImportSourceOutput{Body: toImportSourceResponse(*created)}, nil
	})

	huma.Register(admin, huma.Operation{
		OperationID: "updateImportSource",
		Method:      http.MethodPut,
		Path:        "/import-sources/{id}",
		Summary:     "Update periodic import source",
		Description: "Updates a gallery-dl periodic import source and reconciles River Periodic Jobs.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, input *UpdateImportSourceInput) (*ImportSourceOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		id, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		updated, err := importSvc.UpdateSource(ctx, id, toSourceInput(input.Body))
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		return &ImportSourceOutput{Body: toImportSourceResponse(*updated)}, nil
	})

	huma.Register(admin, huma.Operation{
		OperationID:   "deleteImportSource",
		Method:        http.MethodDelete,
		Path:          "/import-sources/{id}",
		Summary:       "Delete periodic import source",
		Description:   "Removes a periodic import source and unschedules its River Periodic Job.",
		Tags:          []string{"Admin"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *ImportSourceIDInput) (*struct{}, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		id, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		if err := importSvc.DeleteSource(ctx, id); err != nil {
			return nil, mapImportError(logger, err)
		}
		return nil, nil
	})

	huma.Register(admin, huma.Operation{
		OperationID:   "runImportSource",
		Method:        http.MethodPost,
		Path:          "/import-sources/{id}/run",
		Summary:       "Run periodic import source immediately",
		Description:   "Enqueues an immediate gallery-dl import run for the specified periodic source.",
		Tags:          []string{"Admin"},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, input *RunImportSourceInput) (*ImportRunOutput, error) {
		if err := ensureSvc(); err != nil {
			return nil, err
		}
		id, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		run, err := importSvc.RunSourceNow(ctx, id, input.Body.AbortAfterSkips, input.Body.MaxItems)
		if err != nil {
			return nil, mapImportError(logger, err)
		}
		return &ImportRunOutput{Body: toImportRunResponse(*run)}, nil
	})
}

func toSourceInput(b UpsertImportSourceBody) importer.SourceInput {
	var extra json.RawMessage
	if len(b.ExtraOptions) > 0 {
		if raw, err := json.Marshal(b.ExtraOptions); err == nil {
			extra = raw
		}
	}
	return importer.SourceInput{
		Name:            b.Name,
		Site:            b.Site,
		URL:             b.URL,
		Enabled:         b.Enabled,
		IntervalMinutes: b.IntervalMinutes,
		AbortAfterSkips: b.AbortAfterSkips,
		MaxItemsPerRun:  b.MaxItemsPerRun,
		SleepMinSec:     b.SleepMinSec,
		SleepMaxSec:     b.SleepMaxSec,
		SleepRequestMin: b.SleepRequestMin,
		SleepRequestMax: b.SleepRequestMax,
		CookieProfile:   b.CookieProfile,
		EnableRealCls:   b.EnableRealCls,
		ExtraOptions:    extra,
	}
}

func toImportSourceResponse(src db.ImportSource) ImportSourceResponse {
	var extra map[string]any
	if len(src.ExtraOptions) > 0 {
		_ = json.Unmarshal(src.ExtraOptions, &extra)
	}
	return ImportSourceResponse{
		ID:              src.ID.String(),
		Name:            src.Name,
		Site:            src.Site,
		URL:             src.URL,
		Enabled:         src.Enabled,
		IntervalMinutes: src.IntervalMinutes,
		AbortAfterSkips: src.AbortAfterSkips,
		MaxItemsPerRun:  src.MaxItemsPerRun,
		SleepMinSec:     src.SleepMinSec,
		SleepMaxSec:     src.SleepMaxSec,
		SleepRequestMin: src.SleepRequestMin,
		SleepRequestMax: src.SleepRequestMax,
		CookieProfile:   src.CookieProfile,
		EnableRealCls:   src.EnableRealCls,
		ExtraOptions:    extra,
		LastRunAt:       src.LastRunAt,
		LastStatus:      src.LastStatus,
		LastError:       src.LastError,
		CreatedAt:       src.CreatedAt,
		UpdatedAt:       src.UpdatedAt,
	}
}

func toImportRunResponse(run db.ImportRun) ImportRunResponse {
	var srcID *string
	if run.SourceID != nil {
		s := run.SourceID.String()
		srcID = &s
	}
	var resumedFromID *string
	if run.ResumedFromRunID != nil {
		s := run.ResumedFromRunID.String()
		resumedFromID = &s
	}
	canResume := run.Status != db.ImportStatusQueued &&
		run.Status != db.ImportStatusRunning &&
		run.ResumeCursor != nil &&
		*run.ResumeCursor != ""
	return ImportRunResponse{
		ID:               run.ID.String(),
		SourceID:         srcID,
		ResumedFromRunID: resumedFromID,
		Trigger:          run.Trigger,
		TargetURL:        run.TargetURL,
		SiteHint:         run.SiteHint,
		EnableRealCls:    run.EnableRealCls,
		Status:           run.Status,
		RiverJobID:       run.RiverJobID,
		DiscoveredCount:  run.DiscoveredCount,
		ImportedCount:    run.ImportedCount,
		SkippedCount:     run.SkippedCount,
		FailedCount:      run.FailedCount,
		AbortedEarly:     run.AbortedEarly,
		CanResume:        canResume,
		ErrorMessage:     run.ErrorMessage,
		StartedAt:        run.StartedAt,
		FinishedAt:       run.FinishedAt,
		CreatedAt:        run.CreatedAt,
	}
}

func toImportCredentialResponse(c importer.CredentialSummary) ImportCredentialResponse {
	keys := c.OptionKeys
	if keys == nil {
		keys = []string{}
	}
	return ImportCredentialResponse{
		ID:         c.ID.String(),
		Name:       c.Name,
		Site:       c.Site,
		HasCookie:  c.HasCookie,
		OptionKeys: keys,
		CreatedAt:  c.CreatedAt,
		UpdatedAt:  c.UpdatedAt,
	}
}

func mapImportError(logger *slog.Logger, err error) error {
	var vErr *importer.ValidationError
	if errors.As(err, &vErr) {
		return huma.Error422UnprocessableEntity(
			"Invalid import parameters",
			&huma.ErrorDetail{
				Location: "body." + vErr.Field,
				Message:  vErr.Message,
			},
		)
	}
	if errors.Is(err, importer.ErrSourceNotFound) {
		return huma.Error404NotFound("Import source not found")
	}
	if errors.Is(err, importer.ErrRunNotFound) {
		return huma.Error404NotFound("Import run not found")
	}
	if errors.Is(err, importer.ErrCredentialNotFound) {
		return huma.Error404NotFound("Import credential not found")
	}
	if errors.Is(err, importer.ErrSourceAlreadyRunning) {
		return huma.Error409Conflict("An import run is already active for this source")
	}
	if errors.Is(err, importer.ErrRunNotCancellable) {
		return huma.Error409Conflict("Import run is already finished")
	}
	if errors.Is(err, importer.ErrRunNotResumable) {
		return huma.Error409Conflict("Import run does not have a saved resume cursor or is still active")
	}
	logger.Error("import operation failed", "error", err)
	return huma.Error500InternalServerError("Import operation failed")
}
