package testutil

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

var _ db.SavedSearchRepository = (*MemorySavedSearchRepo)(nil)

// MemorySavedSearchRepo is a thread-safe in-memory db.SavedSearchRepository fake for unit tests.
type MemorySavedSearchRepo struct {
	mu    sync.Mutex
	items map[uuid.UUID]db.SavedSearch
	Err   error
}

// NewMemorySavedSearchRepo creates an empty MemorySavedSearchRepo.
func NewMemorySavedSearchRepo() *MemorySavedSearchRepo {
	return &MemorySavedSearchRepo{
		items: make(map[uuid.UUID]db.SavedSearch),
	}
}

func cloneSavedSearch(src db.SavedSearch) db.SavedSearch {
	cp := src
	cp.Tags = append([]string{}, src.Tags...)
	cp.ExcludeTags = append([]string{}, src.ExcludeTags...)
	return cp
}

func normalizeSavedSearchForMemory(s *db.SavedSearch) error {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		return fmt.Errorf("saved search name must not be empty")
	}
	if len([]rune(s.Name)) > 120 {
		return fmt.Errorf("saved search name exceeds 120 characters")
	}
	normSlice := func(in []string) []string {
		seen := make(map[string]struct{}, len(in))
		out := make([]string, 0, len(in))
		for _, raw := range in {
			norm := db.NormalizeTagName(raw)
			if norm == "" {
				continue
			}
			if _, ok := seen[norm]; !ok {
				seen[norm] = struct{}{}
				out = append(out, norm)
			}
		}
		return out
	}
	s.Tags = normSlice(s.Tags)
	s.ExcludeTags = normSlice(s.ExcludeTags)
	s.Query = strings.TrimSpace(s.Query)
	if s.Tagged == "" {
		s.Tagged = db.LibraryTaggedAll
	}
	if !db.IsValidLibraryTagged(s.Tagged) {
		return fmt.Errorf("invalid tagged filter %q", s.Tagged)
	}
	if s.GroupBy == "" {
		s.GroupBy = db.LibraryGroupNone
	}
	if !db.IsValidLibraryGroupBy(s.GroupBy) {
		return fmt.Errorf("invalid group_by %q", s.GroupBy)
	}
	if s.Sort == "" {
		s.Sort = db.LibrarySortNewest
	}
	if !db.IsValidLibrarySort(s.Sort) {
		return fmt.Errorf("invalid sort %q", s.Sort)
	}
	return nil
}

func (m *MemorySavedSearchRepo) listLocked() []db.SavedSearch {
	out := make([]db.SavedSearch, 0, len(m.items))
	for _, item := range m.items {
		out = append(out, cloneSavedSearch(item))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Position != out[j].Position {
			return out[i].Position < out[j].Position
		}
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() < out[j].ID.String()
	})
	return out
}

func (m *MemorySavedSearchRepo) ListSavedSearches(_ context.Context) ([]db.SavedSearch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	return m.listLocked(), nil
}

func (m *MemorySavedSearchRepo) GetSavedSearchByID(_ context.Context, id uuid.UUID) (*db.SavedSearch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	item, ok := m.items[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := cloneSavedSearch(item)
	return &cp, nil
}

func (m *MemorySavedSearchRepo) CreateSavedSearch(_ context.Context, search *db.SavedSearch) (*db.SavedSearch, error) {
	if search == nil {
		return nil, fmt.Errorf("saved search must not be nil")
	}
	cp := cloneSavedSearch(*search)
	if err := normalizeSavedSearchForMemory(&cp); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	if cp.ID == uuid.Nil {
		cp.ID = uuid.Must(uuid.NewV7())
	}
	maxPos := -1
	for _, item := range m.items {
		if item.Position > maxPos {
			maxPos = item.Position
		}
	}
	now := time.Now().UTC()
	cp.Position = maxPos + 1
	cp.CreatedAt = now
	cp.UpdatedAt = now
	m.items[cp.ID] = cloneSavedSearch(cp)
	return &cp, nil
}

func (m *MemorySavedSearchRepo) UpdateSavedSearch(_ context.Context, search *db.SavedSearch) (*db.SavedSearch, error) {
	if search == nil || search.ID == uuid.Nil {
		return nil, fmt.Errorf("saved search id is required")
	}
	cp := cloneSavedSearch(*search)
	if err := normalizeSavedSearchForMemory(&cp); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	existing, ok := m.items[cp.ID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp.Position = existing.Position
	cp.CreatedAt = existing.CreatedAt
	cp.UpdatedAt = time.Now().UTC()
	m.items[cp.ID] = cloneSavedSearch(cp)
	return &cp, nil
}

func (m *MemorySavedSearchRepo) DeleteSavedSearch(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	if _, ok := m.items[id]; !ok {
		return db.ErrNotFound
	}
	delete(m.items, id)
	return nil
}

func (m *MemorySavedSearchRepo) ReorderSavedSearches(_ context.Context, orderedIDs []uuid.UUID) ([]db.SavedSearch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	existing := m.listLocked()
	placed := make(map[uuid.UUID]struct{}, len(existing))
	finalOrder := make([]uuid.UUID, 0, len(existing))
	for _, id := range orderedIDs {
		if id == uuid.Nil {
			continue
		}
		if _, dup := placed[id]; dup {
			continue
		}
		if _, ok := m.items[id]; ok {
			placed[id] = struct{}{}
			finalOrder = append(finalOrder, id)
		}
	}
	for _, item := range existing {
		if _, ok := placed[item.ID]; !ok {
			finalOrder = append(finalOrder, item.ID)
		}
	}
	now := time.Now().UTC()
	for pos, id := range finalOrder {
		item := m.items[id]
		if item.Position != pos {
			item.Position = pos
			item.UpdatedAt = now
			m.items[id] = item
		}
	}
	return m.listLocked(), nil
}
