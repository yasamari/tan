package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const maxSavedSearchRows = 200

// ErrSavedSearchLimitReached indicates that the maximum number of saved searches has been reached.
var ErrSavedSearchLimitReached = errors.New("saved search limit reached")

// SavedSearchRepository manages user-saved library search presets and their display order.
type SavedSearchRepository interface {
	ListSavedSearches(ctx context.Context) ([]SavedSearch, error)
	GetSavedSearchByID(ctx context.Context, id uuid.UUID) (*SavedSearch, error)
	CreateSavedSearch(ctx context.Context, search *SavedSearch) (*SavedSearch, error)
	UpdateSavedSearch(ctx context.Context, search *SavedSearch) (*SavedSearch, error)
	DeleteSavedSearch(ctx context.Context, id uuid.UUID) error
	ReorderSavedSearches(ctx context.Context, orderedIDs []uuid.UUID) ([]SavedSearch, error)
}

// BunSavedSearchRepository implements SavedSearchRepository using Bun on PostgreSQL.
type BunSavedSearchRepository struct {
	db *bun.DB
}

var _ SavedSearchRepository = (*BunSavedSearchRepository)(nil)

// NewSavedSearchRepository constructs a BunSavedSearchRepository.
func NewSavedSearchRepository(db *bun.DB) *BunSavedSearchRepository {
	return &BunSavedSearchRepository{db: db}
}

func (r *BunSavedSearchRepository) conn(ctx context.Context) bun.IDB {
	return connFromContext(ctx, r.db)
}

func sanitizeSavedSearchFields(search *SavedSearch) error {
	if search == nil {
		return errors.New("saved search must not be nil")
	}
	search.Name = strings.TrimSpace(search.Name)
	if search.Name == "" {
		return errors.New("saved search name must not be empty")
	}
	if len([]rune(search.Name)) > 120 {
		return errors.New("saved search name exceeds 120 characters")
	}
	search.Tags = normalizeDistinctTagSlice(search.Tags)
	search.ExcludeTags = normalizeDistinctTagSlice(search.ExcludeTags)
	search.Query = strings.TrimSpace(search.Query)
	if search.Tagged == "" {
		search.Tagged = LibraryTaggedAll
	}
	if !IsValidLibraryTagged(search.Tagged) {
		return fmt.Errorf("invalid saved search tagged filter %q", search.Tagged)
	}
	if search.GroupBy == "" {
		search.GroupBy = LibraryGroupNone
	}
	if !IsValidLibraryGroupBy(search.GroupBy) {
		return fmt.Errorf("invalid saved search group_by %q", search.GroupBy)
	}
	if search.Sort == "" {
		search.Sort = LibrarySortNewest
	}
	if !IsValidLibrarySort(search.Sort) {
		return fmt.Errorf("invalid saved search sort %q", search.Sort)
	}
	return nil
}

func normalizeDistinctTagSlice(raw []string) []string {
	if len(raw) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		norm := NormalizeTagName(entry)
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

// ListSavedSearches returns all saved searches ordered by position ASC, created_at DESC, id ASC.
func (r *BunSavedSearchRepository) ListSavedSearches(ctx context.Context) ([]SavedSearch, error) {
	items := make([]SavedSearch, 0)
	if err := r.conn(ctx).NewSelect().
		Model(&items).
		OrderExpr("ss.position ASC, ss.created_at DESC, ss.id ASC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list saved searches: %w", err)
	}
	for i := range items {
		if items[i].Tags == nil {
			items[i].Tags = []string{}
		}
		if items[i].ExcludeTags == nil {
			items[i].ExcludeTags = []string{}
		}
	}
	return items, nil
}

// GetSavedSearchByID loads one saved search by UUID.
func (r *BunSavedSearchRepository) GetSavedSearchByID(ctx context.Context, id uuid.UUID) (*SavedSearch, error) {
	item, err := scanOne[SavedSearch](ctx, r.conn(ctx).NewSelect().
		Model((*SavedSearch)(nil)).
		Where("ss.id = ?", id).
		Limit(1))
	if err != nil {
		return nil, err
	}
	if item.Tags == nil {
		item.Tags = []string{}
	}
	if item.ExcludeTags == nil {
		item.ExcludeTags = []string{}
	}
	return item, nil
}

// CreateSavedSearch appends a new saved search at the end of the ordered list.
func (r *BunSavedSearchRepository) CreateSavedSearch(ctx context.Context, search *SavedSearch) (*SavedSearch, error) {
	cp := *search
	if err := sanitizeSavedSearchFields(&cp); err != nil {
		return nil, err
	}
	if cp.ID == uuid.Nil {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("generate saved search id: %w", err)
		}
		cp.ID = id
	}
	now := time.Now().UTC()
	cp.CreatedAt = now
	cp.UpdatedAt = now

	var created SavedSearch
	err := runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
		count, err := tx.NewSelect().
			Model((*SavedSearch)(nil)).
			Count(ctx)
		if err != nil {
			return fmt.Errorf("count saved searches: %w", err)
		}
		if count >= maxSavedSearchRows {
			return ErrSavedSearchLimitReached
		}
		var nextPos int
		if err := tx.NewSelect().
			Model((*SavedSearch)(nil)).
			ColumnExpr("COALESCE(MAX(position) + 1, 0)").
			Scan(ctx, &nextPos); err != nil {
			return fmt.Errorf("compute next saved search position: %w", err)
		}
		cp.Position = nextPos
		if err := tx.NewInsert().
			Model(&cp).
			Returning("*").
			Scan(ctx, &created); err != nil {
			return fmt.Errorf("insert saved search: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if created.Tags == nil {
		created.Tags = []string{}
	}
	if created.ExcludeTags == nil {
		created.ExcludeTags = []string{}
	}
	return &created, nil
}

// UpdateSavedSearch updates a saved search's name and filter criteria while preserving its position.
func (r *BunSavedSearchRepository) UpdateSavedSearch(ctx context.Context, search *SavedSearch) (*SavedSearch, error) {
	if search == nil || search.ID == uuid.Nil {
		return nil, errors.New("saved search id is required")
	}
	cp := *search
	if err := sanitizeSavedSearchFields(&cp); err != nil {
		return nil, err
	}
	now := time.Now().UTC()

	var updated SavedSearch
	err := r.conn(ctx).NewUpdate().
		Model(&cp).
		Column("name", "tags", "exclude_tags", "query", "tagged", "favorites_only", "group_by", "sort").
		Set("updated_at = ?", now).
		Where("id = ?", cp.ID).
		Returning("*").
		Scan(ctx, &updated)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("update saved search: %w", err)
	}
	if updated.Tags == nil {
		updated.Tags = []string{}
	}
	if updated.ExcludeTags == nil {
		updated.ExcludeTags = []string{}
	}
	return &updated, nil
}

// DeleteSavedSearch removes a saved search by UUID.
func (r *BunSavedSearchRepository) DeleteSavedSearch(ctx context.Context, id uuid.UUID) error {
	res, err := r.conn(ctx).NewDelete().
		Model((*SavedSearch)(nil)).
		Where("id = ?", id).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("delete saved search: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deleted saved search rows: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// ReorderSavedSearches updates position = 0..N-1 according to orderedIDs, appending any omitted rows afterward.
func (r *BunSavedSearchRepository) ReorderSavedSearches(ctx context.Context, orderedIDs []uuid.UUID) ([]SavedSearch, error) {
	uniqueOrdered := deduplicateUUIDs(orderedIDs)
	var result []SavedSearch

	err := runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
		var existing []SavedSearch
		if err := tx.NewSelect().
			Model(&existing).
			OrderExpr("ss.position ASC, ss.created_at DESC, ss.id ASC").
			For("UPDATE").
			Scan(ctx); err != nil {
			return fmt.Errorf("lock saved searches for reorder: %w", err)
		}
		if len(existing) == 0 {
			result = []SavedSearch{}
			return nil
		}

		byID := make(map[uuid.UUID]SavedSearch, len(existing))
		for _, item := range existing {
			byID[item.ID] = item
		}

		finalOrder := make([]uuid.UUID, 0, len(existing))
		placed := make(map[uuid.UUID]struct{}, len(existing))
		for _, id := range uniqueOrdered {
			if _, ok := byID[id]; ok {
				finalOrder = append(finalOrder, id)
				placed[id] = struct{}{}
			}
		}
		for _, item := range existing {
			if _, ok := placed[item.ID]; !ok {
				finalOrder = append(finalOrder, item.ID)
			}
		}

		now := time.Now().UTC()
		result = make([]SavedSearch, 0, len(finalOrder))
		for pos, id := range finalOrder {
			item := byID[id]
			if item.Position != pos {
				if _, err := tx.NewUpdate().
					Model((*SavedSearch)(nil)).
					Set("position = ?", pos).
					Set("updated_at = ?", now).
					Where("id = ?", id).
					Exec(ctx); err != nil {
					return fmt.Errorf("update saved search position: %w", err)
				}
				item.Position = pos
				item.UpdatedAt = now
			}
			if item.Tags == nil {
				item.Tags = []string{}
			}
			if item.ExcludeTags == nil {
				item.ExcludeTags = []string{}
			}
			result = append(result, item)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
