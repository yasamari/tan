package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/uptrace/bun"
)

// ErrActiveImportRunExists is returned when a periodic source already has a queued or running import_runs row.
var ErrActiveImportRunExists = errors.New("import run already active for source")

// ImportRepository persists gallery-dl periodic sources and import execution runs.
type ImportRepository interface {
	CreateSource(ctx context.Context, src *ImportSource) (*ImportSource, error)
	UpdateSource(ctx context.Context, src *ImportSource) (*ImportSource, error)
	DeleteSource(ctx context.Context, id uuid.UUID) error
	GetSourceByID(ctx context.Context, id uuid.UUID) (*ImportSource, error)
	ListSources(ctx context.Context) ([]ImportSource, error)
	UpdateSourceLastRun(ctx context.Context, id uuid.UUID, ranAt time.Time, status string, lastErr *string) error

	CreateRun(ctx context.Context, run *ImportRun) (*ImportRun, error)
	GetRunByID(ctx context.Context, id uuid.UUID) (*ImportRun, error)
	GetActiveRunBySourceID(ctx context.Context, sourceID uuid.UUID) (*ImportRun, error)
	UpdateRun(ctx context.Context, run *ImportRun) error
	ListRuns(ctx context.Context, sourceID *uuid.UUID, limit int) ([]ImportRun, error)
	RecoverStaleRuns(ctx context.Context) (int64, error)
	RecordArchiveEntry(ctx context.Context, entry string) error
	UpsertCredential(ctx context.Context, cred *ImportCredential) (*ImportCredential, error)
	GetCredentialByID(ctx context.Context, id uuid.UUID) (*ImportCredential, error)
	GetCredentialByName(ctx context.Context, name string) (*ImportCredential, error)
	ListCredentials(ctx context.Context) ([]ImportCredential, error)
	DeleteCredential(ctx context.Context, id uuid.UUID) error
}

// BunImportRepository implements ImportRepository using Bun on PostgreSQL.
type BunImportRepository struct {
	db *bun.DB
}

var _ ImportRepository = (*BunImportRepository)(nil)

// NewImportRepository constructs a BunImportRepository.
func NewImportRepository(db *bun.DB) *BunImportRepository {
	return &BunImportRepository{db: db}
}

func (r *BunImportRepository) conn(ctx context.Context) bun.IDB {
	return connFromContext(ctx, r.db)
}

func (r *BunImportRepository) CreateSource(ctx context.Context, src *ImportSource) (*ImportSource, error) {
	src.Site = strings.ToLower(strings.TrimSpace(src.Site))
	now := time.Now().UTC()
	if src.ID == uuid.Nil {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("generate import source id: %w", err)
		}
		src.ID = id
	}
	src.CreatedAt = now
	src.UpdatedAt = now
	if len(src.ExtraOptions) == 0 {
		src.ExtraOptions = json.RawMessage("{}")
	}

	var stored ImportSource
	if err := r.conn(ctx).NewInsert().
		Model(src).
		Returning("*").
		Scan(ctx, &stored); err != nil {
		return nil, fmt.Errorf("create import source: %w", err)
	}
	return &stored, nil
}

func (r *BunImportRepository) UpdateSource(ctx context.Context, src *ImportSource) (*ImportSource, error) {
	src.Site = strings.ToLower(strings.TrimSpace(src.Site))
	src.UpdatedAt = time.Now().UTC()
	if len(src.ExtraOptions) == 0 {
		src.ExtraOptions = json.RawMessage("{}")
	}

	var stored ImportSource
	err := r.conn(ctx).NewUpdate().
		Model(src).
		Column(
			"name",
			"site",
			"url",
			"enabled",
			"interval_minutes",
			"abort_after_skips",
			"max_items_per_run",
			"sleep_min_sec",
			"sleep_max_sec",
			"sleep_request_min",
			"sleep_request_max",
			"cookie_profile",
			"enable_real_cls",
			"extra_options",
			"updated_at",
		).
		Where("id = ?", src.ID).
		Returning("*").
		Scan(ctx, &stored)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("update import source: %w", err)
	}
	return &stored, nil
}

func (r *BunImportRepository) DeleteSource(ctx context.Context, id uuid.UUID) error {
	res, err := r.conn(ctx).NewDelete().
		Model((*ImportSource)(nil)).
		Where("id = ?", id).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("delete import source: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deleted import source rows: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *BunImportRepository) GetSourceByID(ctx context.Context, id uuid.UUID) (*ImportSource, error) {
	return scanOne[ImportSource](ctx, r.conn(ctx).NewSelect().
		Model((*ImportSource)(nil)).
		Where("id = ?", id).
		Limit(1))
}

func (r *BunImportRepository) ListSources(ctx context.Context) ([]ImportSource, error) {
	var sources []ImportSource
	if err := r.conn(ctx).NewSelect().
		Model(&sources).
		OrderExpr("created_at ASC, id ASC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list import sources: %w", err)
	}
	if sources == nil {
		sources = []ImportSource{}
	}
	return sources, nil
}

func (r *BunImportRepository) UpdateSourceLastRun(ctx context.Context, id uuid.UUID, ranAt time.Time, status string, lastErr *string) error {
	_, err := r.conn(ctx).NewUpdate().
		Model((*ImportSource)(nil)).
		Set("last_run_at = ?", ranAt.UTC()).
		Set("last_status = ?", status).
		Set("last_error = ?", lastErr).
		Set("updated_at = NOW()").
		Where("id = ?", id).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("update import source last run: %w", err)
	}
	return nil
}

func (r *BunImportRepository) CreateRun(ctx context.Context, run *ImportRun) (*ImportRun, error) {
	if run.ID == uuid.Nil {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("generate import run id: %w", err)
		}
		run.ID = id
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	var stored ImportRun
	if err := r.conn(ctx).NewInsert().
		Model(run).
		Returning("*").
		Scan(ctx, &stored); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "import_runs_active_source_uidx" {
			return nil, ErrActiveImportRunExists
		}
		return nil, fmt.Errorf("create import run: %w", err)
	}
	return &stored, nil
}

func (r *BunImportRepository) GetRunByID(ctx context.Context, id uuid.UUID) (*ImportRun, error) {
	return scanOne[ImportRun](ctx, r.conn(ctx).NewSelect().
		Model((*ImportRun)(nil)).
		Where("id = ?", id).
		Limit(1))
}

func (r *BunImportRepository) GetActiveRunBySourceID(ctx context.Context, sourceID uuid.UUID) (*ImportRun, error) {
	return scanOne[ImportRun](ctx, r.conn(ctx).NewSelect().
		Model((*ImportRun)(nil)).
		Where("source_id = ? AND status IN (?)", sourceID, bun.In([]string{ImportStatusQueued, ImportStatusRunning})).
		OrderExpr("created_at DESC").
		Limit(1))
}

func (r *BunImportRepository) UpdateRun(ctx context.Context, run *ImportRun) error {
	res, err := r.conn(ctx).NewUpdate().
		Model(run).
		Column(
			"status",
			"river_job_id",
			"discovered_count",
			"imported_count",
			"skipped_count",
			"failed_count",
			"aborted_early",
			"resume_cursor",
			"error_message",
			"started_at",
			"finished_at",
		).
		Where("id = ?", run.ID).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("update import run: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read updated import run rows: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *BunImportRepository) ListRuns(ctx context.Context, sourceID *uuid.UUID, limit int) ([]ImportRun, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	var runs []ImportRun
	q := r.conn(ctx).NewSelect().
		Model(&runs).
		OrderExpr("created_at DESC, id DESC").
		Limit(int64(limit))
	if sourceID != nil && *sourceID != uuid.Nil {
		q = q.Where("source_id = ?", *sourceID)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, fmt.Errorf("list import runs: %w", err)
	}
	if runs == nil {
		runs = []ImportRun{}
	}
	return runs, nil
}

// RecoverStaleRuns marks queued/running import_runs whose backing River job is no longer active as failed,
// preventing crashed workers from permanently locking a periodic source via import_runs_active_source_uidx.
func (r *BunImportRepository) RecoverStaleRuns(ctx context.Context) (int64, error) {
	var riverTable *string
	if err := r.conn(ctx).NewRaw(`SELECT to_regclass('river_job')::text`).Scan(ctx, &riverTable); err != nil {
		return 0, fmt.Errorf("check river_job table: %w", err)
	}
	if riverTable == nil {
		return 0, nil
	}
	res, err := r.conn(ctx).NewRaw(`
		UPDATE import_runs AS ir
		SET status = ?,
		    error_message = COALESCE(ir.error_message, 'worker terminated before completion'),
		    finished_at = NOW()
		WHERE ir.status IN (?, ?)
		  AND (
		      (ir.river_job_id IS NOT NULL AND NOT EXISTS (
		          SELECT 1
		          FROM river_job AS rj
		          WHERE rj.id = ir.river_job_id
		            AND rj.state IN ('available', 'pending', 'running', 'retryable', 'scheduled')
		      ))
		      OR (ir.river_job_id IS NULL AND ir.created_at < NOW() - INTERVAL '5 minutes')
		  )
	`, ImportStatusFailed, ImportStatusQueued, ImportStatusRunning).Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("recover stale import runs: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read recovered stale import runs: %w", err)
	}
	return rows, nil
}

// RecordArchiveEntry persists a gallery-dl download archive key inside the active transaction (if any).
func (r *BunImportRepository) RecordArchiveEntry(ctx context.Context, entry string) error {
	if entry == "" {
		return nil
	}
	_, err := r.conn(ctx).NewRaw(
		`INSERT INTO gallery_dl_archive (entry) VALUES (?) ON CONFLICT (entry) DO NOTHING`,
		entry,
	).Exec(ctx)
	if err != nil {
		return fmt.Errorf("record gallery-dl archive entry: %w", err)
	}
	return nil
}

// UpsertCredential inserts or replaces an encrypted site credential profile keyed by name.
func (r *BunImportRepository) UpsertCredential(ctx context.Context, cred *ImportCredential) (*ImportCredential, error) {
	if cred == nil {
		return nil, errors.New("credential must not be nil")
	}
	cred.Name = strings.TrimSpace(cred.Name)
	cred.Site = strings.ToLower(strings.TrimSpace(cred.Site))
	if cred.OptionKeys == nil {
		cred.OptionKeys = []string{}
	}
	now := time.Now().UTC()
	if cred.ID == uuid.Nil {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("generate credential id: %w", err)
		}
		cred.ID = id
	}
	if cred.CreatedAt.IsZero() {
		cred.CreatedAt = now
	}
	cred.UpdatedAt = now

	var stored ImportCredential
	if err := r.conn(ctx).NewInsert().
		Model(cred).
		On("CONFLICT (name) DO UPDATE").
		Set("site = EXCLUDED.site").
		Set("has_cookie = EXCLUDED.has_cookie").
		Set("option_keys = EXCLUDED.option_keys").
		Set("encrypted_payload = EXCLUDED.encrypted_payload").
		Set("updated_at = EXCLUDED.updated_at").
		Returning("*").
		Scan(ctx, &stored); err != nil {
		return nil, fmt.Errorf("upsert import credential: %w", err)
	}
	if stored.OptionKeys == nil {
		stored.OptionKeys = []string{}
	}
	return &stored, nil
}

// GetCredentialByID returns one stored credential profile by ID.
func (r *BunImportRepository) GetCredentialByID(ctx context.Context, id uuid.UUID) (*ImportCredential, error) {
	cred, err := scanOne[ImportCredential](ctx, r.conn(ctx).NewSelect().
		Model((*ImportCredential)(nil)).
		Where("id = ?", id).
		Limit(1))
	if err != nil {
		return nil, err
	}
	if cred.OptionKeys == nil {
		cred.OptionKeys = []string{}
	}
	return cred, nil
}

// GetCredentialByName returns one stored credential profile by logical name.
func (r *BunImportRepository) GetCredentialByName(ctx context.Context, name string) (*ImportCredential, error) {
	cred, err := scanOne[ImportCredential](ctx, r.conn(ctx).NewSelect().
		Model((*ImportCredential)(nil)).
		Where("name = ?", strings.TrimSpace(name)).
		Limit(1))
	if err != nil {
		return nil, err
	}
	if cred.OptionKeys == nil {
		cred.OptionKeys = []string{}
	}
	return cred, nil
}

// ListCredentials returns all configured import credentials sorted by site and name.
func (r *BunImportRepository) ListCredentials(ctx context.Context) ([]ImportCredential, error) {
	var creds []ImportCredential
	if err := r.conn(ctx).NewSelect().
		Model(&creds).
		OrderExpr("site ASC, name ASC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list import credentials: %w", err)
	}
	for i := range creds {
		if creds[i].OptionKeys == nil {
			creds[i].OptionKeys = []string{}
		}
	}
	if creds == nil {
		creds = []ImportCredential{}
	}
	return creds, nil
}

// DeleteCredential removes an import credential profile by ID.
func (r *BunImportRepository) DeleteCredential(ctx context.Context, id uuid.UUID) error {
	res, err := r.conn(ctx).NewDelete().
		Model((*ImportCredential)(nil)).
		Where("id = ?", id).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("delete import credential: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deleted import credential rows: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}
