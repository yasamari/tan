package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/importer/parser"
)

var (
	ErrSourceNotFound       = errors.New("import source not found")
	ErrSourceAlreadyRunning = errors.New("import source already has an active run")
	ErrRunNotFound          = errors.New("import run not found")
	ErrRunNotCancellable    = errors.New("import run is not queued or running")
	ErrRunNotResumable      = errors.New("import run cannot be resumed")
	ErrCredentialNotFound   = errors.New("import credential not found")
	ErrInvalidInput         = errors.New("invalid import input")
)

// ValidationError carries a field location and message for structured API error responses.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func (e *ValidationError) Unwrap() error {
	return ErrInvalidInput
}

// ImportJobEnqueuer inserts and cancels gallery-dl import jobs in River.
type ImportJobEnqueuer interface {
	EnqueueImportURL(ctx context.Context, req EnqueueImportRequest) (int64, error)
	CancelImportJob(ctx context.Context, jobID int64) error
}

// EnqueueImportRequest describes a River import job submission.
type EnqueueImportRequest struct {
	RunID           *uuid.UUID
	SourceID        *uuid.UUID
	Trigger         string
	TargetURL       string
	SiteHint        string
	EnableRealCls   *bool
	AbortAfterSkips *int
	MaxItems        *int
	CookieProfile   string
	Cursor          string
	ForceReimport   bool
}

// CreateSourceInput defines parameters for creating or updating a periodic import source.
type SourceInput struct {
	Name            string
	Site            string
	URL             string
	Enabled         bool
	IntervalMinutes int
	AbortAfterSkips int
	MaxItemsPerRun  int
	SleepMinSec     *float64
	SleepMaxSec     *float64
	SleepRequestMin *float64
	SleepRequestMax *float64
	CookieProfile   *string
	EnableRealCls   *bool
	ExtraOptions    json.RawMessage
}

// SubmitURLInput defines parameters for a one-off WebUI URL import.
type SubmitURLInput struct {
	URL           string
	EnableRealCls *bool
	MaxItems      *int
	CookieProfile string
	ForceReimport bool
}

// CredentialInput defines parameters for creating or updating an encrypted site credential profile.
type CredentialInput struct {
	Name         string
	Site         string
	Cookie       *string
	ClearCookie  bool
	Options      map[string]string
	ClearOptions bool
}

// CredentialSummary exposes non-secret metadata for a stored site credential profile.
type CredentialSummary struct {
	ID         uuid.UUID
	Name       string
	Site       string
	HasCookie  bool
	OptionKeys []string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Service manages periodic import sources, one-off URL imports, run history, and encrypted credentials.
type Service struct {
	repo     db.ImportRepository
	tx       db.Transactor
	enqueuer ImportJobEnqueuer
	notifier events.Notifier
	cipher   *CredentialCipher
	logDir   string
	logger   *slog.Logger
}

// SetTransactor attaches a Transactor so run creation and River job enqueueing commit atomically.
func (s *Service) SetTransactor(tx db.Transactor) {
	s.tx = tx
}

// SetLogDir configures the directory where per-run gallery-dl log files are stored.
func (s *Service) SetLogDir(dir string) {
	s.logDir = strings.TrimSpace(dir)
}

// NewService constructs an importer Service.
func NewService(
	repo db.ImportRepository,
	enqueuer ImportJobEnqueuer,
	notifier events.Notifier,
	cipher *CredentialCipher,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		repo:     repo,
		enqueuer: enqueuer,
		notifier: notifier,
		cipher:   cipher,
		logger:   logger,
	}
}

// CookieProfiles returns the sorted names of stored credential profiles that include a cookie.
func (s *Service) CookieProfiles(ctx context.Context) []string {
	creds, err := s.repo.ListCredentials(ctx)
	if err != nil {
		return []string{}
	}
	names := make([]string, 0, len(creds))
	for _, c := range creds {
		if c.HasCookie {
			names = append(names, c.Name)
		}
	}
	sort.Strings(names)
	return names
}

// ConfiguredTokens returns sorted unique site names that have stored extractor option credentials.
func (s *Service) ConfiguredTokens(ctx context.Context) []string {
	creds, err := s.repo.ListCredentials(ctx)
	if err != nil {
		return []string{}
	}
	seen := make(map[string]struct{}, len(creds))
	for _, c := range creds {
		if len(c.OptionKeys) > 0 {
			seen[c.Site] = struct{}{}
		}
	}
	names := make([]string, 0, len(seen))
	for site := range seen {
		names = append(names, site)
	}
	sort.Strings(names)
	return names
}

// ListCredentials returns non-secret summaries for all stored site credentials.
func (s *Service) ListCredentials(ctx context.Context) ([]CredentialSummary, error) {
	creds, err := s.repo.ListCredentials(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CredentialSummary, 0, len(creds))
	for _, c := range creds {
		out = append(out, toCredentialSummary(c))
	}
	return out, nil
}

// UpsertCredential encrypts and stores a site credential profile (cookie and/or extractor options).
func (s *Service) UpsertCredential(ctx context.Context, in CredentialInput) (*CredentialSummary, error) {
	if s.cipher == nil {
		return nil, ErrCredentialCipherUnavailable
	}
	name := strings.TrimSpace(in.Name)
	if !isValidCredentialName(name) {
		return nil, &ValidationError{Field: "name", Message: "must be 1-64 characters of letters, digits, '.', '_', or '-'"}
	}
	site := strings.ToLower(strings.TrimSpace(in.Site))
	if !isValidOptionKey(site) {
		return nil, &ValidationError{Field: "site", Message: "must be a lowercase extractor key (e.g. twitter, pixiv, danbooru)"}
	}

	payload := CredentialSecretPayload{Options: map[string]string{}}
	existing, err := s.repo.GetCredentialByName(ctx, name)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	if existing != nil {
		prev, decErr := s.cipher.Decrypt(existing.EncryptedPayload)
		if decErr != nil {
			return nil, fmt.Errorf("decrypt existing credential %q: %w", name, decErr)
		}
		payload = prev
		if payload.Options == nil {
			payload.Options = map[string]string{}
		}
	}

	if in.ClearCookie {
		payload.Cookie = ""
	} else if in.Cookie != nil {
		trimmed := strings.TrimSpace(*in.Cookie)
		if trimmed != "" {
			payload.Cookie = trimmed + "\n"
		}
	}

	if in.ClearOptions {
		payload.Options = map[string]string{}
	} else if in.Options != nil {
		for rawK, rawV := range in.Options {
			k := strings.TrimSpace(rawK)
			if !isValidOptionKey(strings.ToLower(k)) {
				return nil, &ValidationError{Field: "options", Message: fmt.Sprintf("invalid option key %q", rawK)}
			}
			if _, blocked := blockedExtraOptionKeys[strings.ToLower(k)]; blocked {
				return nil, &ValidationError{Field: "options", Message: fmt.Sprintf("option key %q is not allowed", rawK)}
			}
			v := strings.TrimSpace(rawV)
			if v == "" {
				delete(payload.Options, k)
			} else {
				payload.Options[k] = v
			}
		}
	}

	hasCookie := strings.TrimSpace(payload.Cookie) != ""
	optionKeys := make([]string, 0, len(payload.Options))
	for k := range payload.Options {
		optionKeys = append(optionKeys, k)
	}
	sort.Strings(optionKeys)

	if !hasCookie && len(optionKeys) == 0 {
		return nil, &ValidationError{Field: "cookie", Message: "at least a cookie or one credential option is required"}
	}

	encrypted, err := s.cipher.Encrypt(payload)
	if err != nil {
		return nil, err
	}

	stored, err := s.repo.UpsertCredential(ctx, &db.ImportCredential{
		Name:             name,
		Site:             site,
		HasCookie:        hasCookie,
		OptionKeys:       optionKeys,
		EncryptedPayload: encrypted,
	})
	if err != nil {
		return nil, err
	}
	summary := toCredentialSummary(*stored)
	return &summary, nil
}

// DeleteCredential removes a stored site credential profile by ID.
func (s *Service) DeleteCredential(ctx context.Context, id uuid.UUID) error {
	if err := s.repo.DeleteCredential(ctx, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrCredentialNotFound
		}
		return err
	}
	return nil
}

func toCredentialSummary(c db.ImportCredential) CredentialSummary {
	keys := c.OptionKeys
	if keys == nil {
		keys = []string{}
	}
	return CredentialSummary{
		ID:         c.ID,
		Name:       c.Name,
		Site:       c.Site,
		HasCookie:  c.HasCookie,
		OptionKeys: keys,
		CreatedAt:  c.CreatedAt,
		UpdatedAt:  c.UpdatedAt,
	}
}

func isValidCredentialName(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if i == 0 && !isAlphaNum {
			return false
		}
		if !isAlphaNum && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

func (s *Service) ListSources(ctx context.Context) ([]db.ImportSource, error) {
	return s.repo.ListSources(ctx)
}

func (s *Service) CreateSource(ctx context.Context, in SourceInput) (*db.ImportSource, error) {
	src, err := s.validateSourceInput(ctx, in)
	if err != nil {
		return nil, err
	}
	created, err := s.repo.CreateSource(ctx, src)
	if err != nil {
		return nil, err
	}
	s.notifySourcesChanged(ctx)
	return created, nil
}

func (s *Service) UpdateSource(ctx context.Context, id uuid.UUID, in SourceInput) (*db.ImportSource, error) {
	src, err := s.validateSourceInput(ctx, in)
	if err != nil {
		return nil, err
	}
	src.ID = id
	updated, err := s.repo.UpdateSource(ctx, src)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrSourceNotFound
		}
		return nil, err
	}
	s.notifySourcesChanged(ctx)
	return updated, nil
}

func (s *Service) DeleteSource(ctx context.Context, id uuid.UUID) error {
	if err := s.repo.DeleteSource(ctx, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrSourceNotFound
		}
		return err
	}
	s.notifySourcesChanged(ctx)
	return nil
}

// RunSourceNow atomically creates a queued import_runs row and enqueues an immediate River job for source id.
func (s *Service) RunSourceNow(ctx context.Context, id uuid.UUID, abortAfterSkips *int, maxItems *int) (*db.ImportRun, error) {
	src, err := s.repo.GetSourceByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrSourceNotFound
		}
		return nil, err
	}
	if s.enqueuer == nil {
		return nil, errors.New("import job enqueuer is not configured")
	}

	var run *db.ImportRun
	runAttempt := func() error {
		execFn := func(ctx context.Context) error {
			site := src.Site
			effectiveMaxItems := src.MaxItemsPerRun
			if maxItems != nil {
				effectiveMaxItems = *maxItems
			}
			created, err := s.repo.CreateRun(ctx, &db.ImportRun{
				SourceID:      &src.ID,
				Trigger:       db.ImportTriggerManualSource,
				TargetURL:     src.URL,
				SiteHint:      &site,
				CookieProfile: src.CookieProfile,
				MaxItems:      effectiveMaxItems,
				EnableRealCls: src.EnableRealCls,
				Status:        db.ImportStatusQueued,
			})
			if err != nil {
				if errors.Is(err, db.ErrActiveImportRunExists) {
					return ErrSourceAlreadyRunning
				}
				return err
			}

			var cookieProfile string
			if src.CookieProfile != nil {
				cookieProfile = *src.CookieProfile
			}
			jobID, err := s.enqueuer.EnqueueImportURL(ctx, EnqueueImportRequest{
				RunID:           &created.ID,
				SourceID:        &src.ID,
				Trigger:         db.ImportTriggerManualSource,
				TargetURL:       src.URL,
				SiteHint:        src.Site,
				EnableRealCls:   src.EnableRealCls,
				AbortAfterSkips: abortAfterSkips,
				MaxItems:        maxItems,
				CookieProfile:   cookieProfile,
			})
			if err != nil {
				return err
			}
			created.RiverJobID = &jobID
			if err := s.repo.UpdateRun(ctx, created); err != nil {
				return err
			}
			run = created
			return nil
		}
		if s.tx != nil {
			return s.tx.RunInTx(ctx, execFn)
		}
		return execFn(ctx)
	}

	if err := runAttempt(); err != nil {
		if errors.Is(err, ErrSourceAlreadyRunning) {
			// Self-heal any orphaned queued/running rows from crashed workers and retry once.
			if recovered, recErr := s.repo.RecoverStaleRuns(ctx); recErr == nil && recovered > 0 {
				s.logger.Warn("recovered stale import runs before retrying source run", "count", recovered, "source_id", id)
				if retryErr := runAttempt(); retryErr != nil {
					return nil, retryErr
				}
				return run, nil
			}
		}
		return nil, err
	}
	return run, nil
}

// SubmitURL validates a one-off URL import request, atomically persists a queued import_runs record,
// and enqueues the River job.
func (s *Service) SubmitURL(ctx context.Context, in SubmitURLInput) (*db.ImportRun, error) {
	rawURL := strings.TrimSpace(in.URL)
	if err := validateHTTPURL(rawURL); err != nil {
		return nil, &ValidationError{Field: "url", Message: err.Error()}
	}
	if in.MaxItems != nil && *in.MaxItems < 0 {
		return nil, &ValidationError{Field: "max_items", Message: "must be >= 0"}
	}
	cookieProfile := strings.TrimSpace(in.CookieProfile)
	if cookieProfile != "" {
		if _, err := s.repo.GetCredentialByName(ctx, cookieProfile); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return nil, &ValidationError{Field: "cookie_profile", Message: "unknown credential profile"}
			}
			return nil, err
		}
	}
	if s.enqueuer == nil {
		return nil, errors.New("import job enqueuer is not configured")
	}

	var run *db.ImportRun
	execFn := func(ctx context.Context) error {
		site := parser.DetectSiteFromURL(rawURL)
		var cookiePtr *string
		if cookieProfile != "" {
			cp := cookieProfile
			cookiePtr = &cp
		}
		storedMaxItems := 0
		if in.MaxItems != nil {
			storedMaxItems = *in.MaxItems
		}
		created, err := s.repo.CreateRun(ctx, &db.ImportRun{
			Trigger:       db.ImportTriggerManualURL,
			TargetURL:     rawURL,
			SiteHint:      &site,
			CookieProfile: cookiePtr,
			MaxItems:      storedMaxItems,
			EnableRealCls: in.EnableRealCls,
			Status:        db.ImportStatusQueued,
		})
		if err != nil {
			return err
		}

		jobID, err := s.enqueuer.EnqueueImportURL(ctx, EnqueueImportRequest{
			RunID:         &created.ID,
			Trigger:       db.ImportTriggerManualURL,
			TargetURL:     rawURL,
			SiteHint:      site,
			EnableRealCls: in.EnableRealCls,
			MaxItems:      in.MaxItems,
			CookieProfile: cookieProfile,
			ForceReimport: in.ForceReimport,
		})
		if err != nil {
			return err
		}
		created.RiverJobID = &jobID
		if err := s.repo.UpdateRun(ctx, created); err != nil {
			return err
		}
		run = created
		return nil
	}
	if s.tx != nil {
		if err := s.tx.RunInTx(ctx, execFn); err != nil {
			return nil, err
		}
	} else if err := execFn(ctx); err != nil {
		return nil, err
	}
	return run, nil
}

func (s *Service) ListRuns(ctx context.Context, sourceID *uuid.UUID, limit int) ([]db.ImportRun, error) {
	return s.repo.ListRuns(ctx, sourceID, limit)
}

// GetRunLog reads a byte-range or tail chunk of the gallery-dl log for the specified import run.
func (s *Service) GetRunLog(ctx context.Context, id uuid.UUID, offset *int64, limit int) (*RunLogResult, error) {
	run, err := s.repo.GetRunByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrRunNotFound
		}
		return nil, err
	}
	chunk, err := ReadRunLog(s.logDir, run.ID, offset, limit)
	if err != nil {
		return nil, err
	}
	return &RunLogResult{
		RunID:  run.ID,
		Status: run.Status,
		Chunk:  *chunk,
	}, nil
}

// CancelRun cancels a queued or running import run, requesting River job cancellation so any active
// gallery-dl child process receives SIGTERM via its process group.
func (s *Service) CancelRun(ctx context.Context, id uuid.UUID) (*db.ImportRun, error) {
	run, err := s.repo.GetRunByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrRunNotFound
		}
		return nil, err
	}
	if run.Status != db.ImportStatusQueued && run.Status != db.ImportStatusRunning {
		return nil, ErrRunNotCancellable
	}

	if run.RiverJobID != nil && *run.RiverJobID > 0 && s.enqueuer != nil {
		if err := s.enqueuer.CancelImportJob(ctx, *run.RiverJobID); err != nil {
			s.logger.Warn("failed to cancel river job for import run", "run_id", run.ID, "river_job_id", *run.RiverJobID, "error", err)
		}
	}

	now := time.Now().UTC()
	run.Status = db.ImportStatusCancelled
	run.FinishedAt = &now
	if err := s.repo.UpdateRun(ctx, run); err != nil {
		return nil, err
	}
	if run.SourceID != nil {
		_ = s.repo.UpdateSourceLastRun(ctx, *run.SourceID, now, db.ImportStatusCancelled, nil)
	}
	return run, nil
}

// ResumeRun creates a new queued import run continuing from a previous run's saved gallery-dl cursor.
func (s *Service) ResumeRun(ctx context.Context, id uuid.UUID, maxItemsOverride *int) (*db.ImportRun, error) {
	if maxItemsOverride != nil && *maxItemsOverride < 0 {
		return nil, &ValidationError{Field: "max_items", Message: "must be >= 0"}
	}
	prev, err := s.repo.GetRunByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrRunNotFound
		}
		return nil, err
	}
	if prev.Status == db.ImportStatusQueued || prev.Status == db.ImportStatusRunning {
		return nil, ErrRunNotResumable
	}
	if prev.ResumeCursor == nil || strings.TrimSpace(*prev.ResumeCursor) == "" {
		return nil, ErrRunNotResumable
	}
	if s.enqueuer == nil {
		return nil, errors.New("import job enqueuer is not configured")
	}

	cursor := strings.TrimSpace(*prev.ResumeCursor)
	targetURL := prev.TargetURL
	site := ""
	if prev.SiteHint != nil {
		site = strings.TrimSpace(*prev.SiteHint)
	}
	if site == "" {
		site = parser.DetectSiteFromURL(targetURL)
	}
	enableRealCls := prev.EnableRealCls
	var cookieProfile string
	if prev.CookieProfile != nil {
		cookieProfile = strings.TrimSpace(*prev.CookieProfile)
	}
	effectiveMaxItems := prev.MaxItems
	trigger := prev.Trigger
	if trigger == db.ImportTriggerPeriodic {
		trigger = db.ImportTriggerManualSource
	}

	var sourceID *uuid.UUID
	if prev.SourceID != nil {
		if src, srcErr := s.repo.GetSourceByID(ctx, *prev.SourceID); srcErr == nil && src != nil {
			sid := src.ID
			sourceID = &sid
			targetURL = src.URL
			site = src.Site
			if enableRealCls == nil {
				enableRealCls = src.EnableRealCls
			}
			if cookieProfile == "" && src.CookieProfile != nil {
				cookieProfile = strings.TrimSpace(*src.CookieProfile)
			}
			if effectiveMaxItems == 0 {
				effectiveMaxItems = src.MaxItemsPerRun
			}
		} else {
			// Source was deleted; fall back to a standalone manual URL resume.
			trigger = db.ImportTriggerManualURL
		}
	}
	if maxItemsOverride != nil {
		effectiveMaxItems = *maxItemsOverride
	}

	var cookiePtr *string
	if cookieProfile != "" {
		cp := cookieProfile
		cookiePtr = &cp
	}
	abortAfterSkips := 0
	maxItemsArg := effectiveMaxItems

	var run *db.ImportRun
	runAttempt := func() error {
		execFn := func(ctx context.Context) error {
			siteCopy := site
			prevID := prev.ID
			created, createErr := s.repo.CreateRun(ctx, &db.ImportRun{
				SourceID:         sourceID,
				ResumedFromRunID: &prevID,
				Trigger:          trigger,
				TargetURL:        targetURL,
				SiteHint:         &siteCopy,
				CookieProfile:    cookiePtr,
				MaxItems:         effectiveMaxItems,
				EnableRealCls:    enableRealCls,
				Status:           db.ImportStatusQueued,
			})
			if createErr != nil {
				if errors.Is(createErr, db.ErrActiveImportRunExists) {
					return ErrSourceAlreadyRunning
				}
				return createErr
			}

			jobID, enqErr := s.enqueuer.EnqueueImportURL(ctx, EnqueueImportRequest{
				RunID:           &created.ID,
				SourceID:        sourceID,
				Trigger:         trigger,
				TargetURL:       targetURL,
				SiteHint:        site,
				EnableRealCls:   enableRealCls,
				AbortAfterSkips: &abortAfterSkips,
				MaxItems:        &maxItemsArg,
				CookieProfile:   cookieProfile,
				Cursor:          cursor,
			})
			if enqErr != nil {
				return enqErr
			}
			created.RiverJobID = &jobID
			if updErr := s.repo.UpdateRun(ctx, created); updErr != nil {
				return updErr
			}
			run = created
			return nil
		}
		if s.tx != nil {
			return s.tx.RunInTx(ctx, execFn)
		}
		return execFn(ctx)
	}

	if err := runAttempt(); err != nil {
		if errors.Is(err, ErrSourceAlreadyRunning) {
			if recovered, recErr := s.repo.RecoverStaleRuns(ctx); recErr == nil && recovered > 0 {
				s.logger.Warn("recovered stale import runs before retrying resume", "count", recovered, "prev_run_id", id)
				if retryErr := runAttempt(); retryErr != nil {
					return nil, retryErr
				}
				return run, nil
			}
		}
		return nil, err
	}
	return run, nil
}

func (s *Service) validateSourceInput(ctx context.Context, in SourceInput) (*db.ImportSource, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, &ValidationError{Field: "name", Message: "must not be empty"}
	}
	rawURL := strings.TrimSpace(in.URL)
	if err := validateHTTPURL(rawURL); err != nil {
		return nil, &ValidationError{Field: "url", Message: err.Error()}
	}
	site := strings.ToLower(strings.TrimSpace(in.Site))
	if site == "" {
		site = parser.DetectSiteFromURL(rawURL)
	}
	if in.IntervalMinutes < 5 {
		return nil, &ValidationError{Field: "interval_minutes", Message: "must be at least 5 minutes"}
	}
	if in.AbortAfterSkips < 0 {
		return nil, &ValidationError{Field: "abort_after_skips", Message: "must be >= 0"}
	}
	if in.MaxItemsPerRun < 0 {
		return nil, &ValidationError{Field: "max_items_per_run", Message: "must be >= 0"}
	}
	if in.SleepMinSec != nil && *in.SleepMinSec < 0 {
		return nil, &ValidationError{Field: "sleep_min_sec", Message: "must be >= 0"}
	}
	if in.SleepMinSec != nil && in.SleepMaxSec != nil && *in.SleepMaxSec < *in.SleepMinSec {
		return nil, &ValidationError{Field: "sleep_max_sec", Message: "must be >= sleep_min_sec"}
	}
	if in.SleepRequestMin != nil && *in.SleepRequestMin < 0 {
		return nil, &ValidationError{Field: "sleep_request_min", Message: "must be >= 0"}
	}
	if in.SleepRequestMin != nil && in.SleepRequestMax != nil && *in.SleepRequestMax < *in.SleepRequestMin {
		return nil, &ValidationError{Field: "sleep_request_max", Message: "must be >= sleep_request_min"}
	}
	var cookiePtr *string
	if in.CookieProfile != nil {
		trimmed := strings.TrimSpace(*in.CookieProfile)
		if trimmed != "" {
			if _, err := s.repo.GetCredentialByName(ctx, trimmed); err != nil {
				if errors.Is(err, db.ErrNotFound) {
					return nil, &ValidationError{Field: "cookie_profile", Message: "unknown credential profile"}
				}
				return nil, err
			}
			cookiePtr = &trimmed
		}
	}
	extra := in.ExtraOptions
	if len(extra) == 0 {
		extra = json.RawMessage("{}")
	} else if !json.Valid(extra) {
		return nil, &ValidationError{Field: "extra_options", Message: "must be valid JSON"}
	}

	return &db.ImportSource{
		Name:            name,
		Site:            site,
		URL:             rawURL,
		Enabled:         in.Enabled,
		IntervalMinutes: in.IntervalMinutes,
		AbortAfterSkips: in.AbortAfterSkips,
		MaxItemsPerRun:  in.MaxItemsPerRun,
		SleepMinSec:     in.SleepMinSec,
		SleepMaxSec:     in.SleepMaxSec,
		SleepRequestMin: in.SleepRequestMin,
		SleepRequestMax: in.SleepRequestMax,
		CookieProfile:   cookiePtr,
		EnableRealCls:   in.EnableRealCls,
		ExtraOptions:    extra,
	}, nil
}

func (s *Service) notifySourcesChanged(ctx context.Context) {
	if s.notifier == nil {
		return
	}
	if err := s.notifier.Notify(ctx, events.ChannelImportSourcesChanged, "updated"); err != nil {
		s.logger.Warn("failed to notify import_sources_changed", "error", err)
	}
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("must be a valid http or https URL")
	}
	return nil
}
