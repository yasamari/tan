package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
)

// TagTranslationRow represents a single row to import into tag_translations.
type TagTranslationRow struct {
	TagName string
	Lang    string
	Label   string
}

// TagSearchAliasRow represents a single row to import into tag_search_aliases.
type TagSearchAliasRow struct {
	TagName string
	Terms   []string
}

// TagIndexSyncState records metadata about the last successful tag index bundle sync.
type TagIndexSyncState struct {
	bun.BaseModel `bun:"table:tag_index_sync_state,alias:tiss"`

	SourceURL     string    `bun:",pk" json:"source_url"`
	ETag          string    `bun:"etag" json:"etag,omitempty"`
	LastModified  string    `bun:"last_modified" json:"last_modified,omitempty"`
	BundleVersion int       `bun:",notnull" json:"bundle_version"`
	BuiltDate     int       `bun:",notnull" json:"built_date"`
	TagCount      int       `bun:",notnull" json:"tag_count"`
	SyncedAt      time.Time `bun:",notnull" json:"synced_at"`
}

// ReplaceTagIndexParams bundles a full replacement snapshot for tag translations and search aliases.
type ReplaceTagIndexParams struct {
	SourceURL     string
	ETag          string
	LastModified  string
	BundleVersion int
	BuiltDate     int
	TagCount      int
	Translations  []TagTranslationRow
	Aliases       []TagSearchAliasRow
}

// TagIndexRepository persists danbooru-tag-index translations, search aliases, and sync metadata.
type TagIndexRepository interface {
	GetSyncState(ctx context.Context, sourceURL string) (*TagIndexSyncState, error)
	GetLatestSyncState(ctx context.Context) (*TagIndexSyncState, error)
	ReplaceTagIndex(ctx context.Context, params ReplaceTagIndexParams) error
}

// BunTagIndexRepository implements TagIndexRepository backed by PostgreSQL via Bun.
// ReplaceTagIndex acquires the underlying pgx.Conn via database/sql's Raw hook to use CopyFrom.
type BunTagIndexRepository struct {
	db *bun.DB
}

var _ TagIndexRepository = (*BunTagIndexRepository)(nil)

// NewTagIndexRepository creates a Bun-backed TagIndexRepository.
func NewTagIndexRepository(db *bun.DB) *BunTagIndexRepository {
	return &BunTagIndexRepository{db: db}
}

func (r *BunTagIndexRepository) conn(ctx context.Context) bun.IDB {
	return connFromContext(ctx, r.db)
}

// GetSyncState returns the stored sync state for sourceURL, or nil if not yet synced.
func (r *BunTagIndexRepository) GetSyncState(ctx context.Context, sourceURL string) (*TagIndexSyncState, error) {
	var state TagIndexSyncState
	err := r.conn(ctx).NewSelect().
		Model(&state).
		Where("source_url = ?", sourceURL).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("query tag index sync state: %w", err)
	}
	return &state, nil
}

// GetLatestSyncState returns the most recently synced tag index state, or nil if none exist.
func (r *BunTagIndexRepository) GetLatestSyncState(ctx context.Context) (*TagIndexSyncState, error) {
	var state TagIndexSyncState
	err := r.conn(ctx).NewSelect().
		Model(&state).
		OrderExpr("synced_at DESC").
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("query latest tag index sync state: %w", err)
	}
	return &state, nil
}

// ReplaceTagIndex atomically replaces tag_translations and tag_search_aliases via temp tables and pgx CopyFrom.
func (r *BunTagIndexRepository) ReplaceTagIndex(ctx context.Context, params ReplaceTagIndexParams) error {
	sqlConn, err := r.db.DB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire sql connection for tag index replace: %w", err)
	}
	defer sqlConn.Close() //nolint:errcheck

	return sqlConn.Raw(func(driverConn any) error {
		stdlibConn, ok := driverConn.(*stdlib.Conn)
		if !ok {
			return fmt.Errorf("expected *stdlib.Conn for CopyFrom, got %T", driverConn)
		}
		pgxConn := stdlibConn.Conn()

		tx, err := pgxConn.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin tag index replace tx: %w", err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck

		if _, err := tx.Exec(ctx, `
			CREATE TEMP TABLE tmp_tag_translations (
				tag_name TEXT NOT NULL,
				lang     TEXT NOT NULL,
				label    TEXT NOT NULL
			) ON COMMIT DROP;
			CREATE TEMP TABLE tmp_tag_search_aliases (
				tag_name TEXT NOT NULL,
				terms    TEXT[] NOT NULL
			) ON COMMIT DROP;
		`); err != nil {
			return fmt.Errorf("create temp tag index tables: %w", err)
		}

		if len(params.Translations) > 0 {
			if _, err := tx.CopyFrom(
				ctx,
				pgx.Identifier{"tmp_tag_translations"},
				[]string{"tag_name", "lang", "label"},
				pgx.CopyFromSlice(len(params.Translations), func(i int) ([]any, error) {
					row := params.Translations[i]
					return []any{row.TagName, row.Lang, row.Label}, nil
				}),
			); err != nil {
				return fmt.Errorf("copy tag translations: %w", err)
			}
		}

		if len(params.Aliases) > 0 {
			if _, err := tx.CopyFrom(
				ctx,
				pgx.Identifier{"tmp_tag_search_aliases"},
				[]string{"tag_name", "terms"},
				pgx.CopyFromSlice(len(params.Aliases), func(i int) ([]any, error) {
					row := params.Aliases[i]
					return []any{row.TagName, row.Terms}, nil
				}),
			); err != nil {
				return fmt.Errorf("copy tag search aliases: %w", err)
			}
		}

		if _, err := tx.Exec(ctx, `
			DELETE FROM tag_translations;
			INSERT INTO tag_translations (tag_name, lang, label)
			SELECT LOWER(tag_name), lang, label
			FROM tmp_tag_translations
			ON CONFLICT (tag_name, lang) DO UPDATE SET label = EXCLUDED.label;

			DELETE FROM tag_search_aliases;
			INSERT INTO tag_search_aliases (tag_name, terms)
			SELECT LOWER(tag_name), terms
			FROM tmp_tag_search_aliases
			ON CONFLICT (tag_name) DO UPDATE SET terms = EXCLUDED.terms;
		`); err != nil {
			return fmt.Errorf("replace tag index tables: %w", err)
		}

		var etagPtr, lastModPtr *string
		if params.ETag != "" {
			etagPtr = &params.ETag
		}
		if params.LastModified != "" {
			lastModPtr = &params.LastModified
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO tag_index_sync_state (
				source_url, etag, last_modified, bundle_version, built_date, tag_count, synced_at
			) VALUES ($1, $2, $3, $4, $5, $6, NOW())
			ON CONFLICT (source_url) DO UPDATE SET
				etag = EXCLUDED.etag,
				last_modified = EXCLUDED.last_modified,
				bundle_version = EXCLUDED.bundle_version,
				built_date = EXCLUDED.built_date,
				tag_count = EXCLUDED.tag_count,
				synced_at = NOW()
		`, params.SourceURL, etagPtr, lastModPtr, params.BundleVersion, params.BuiltDate, params.TagCount); err != nil {
			return fmt.Errorf("upsert tag index sync state: %w", err)
		}

		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit tag index replace tx: %w", err)
		}
		return nil
	})
}
