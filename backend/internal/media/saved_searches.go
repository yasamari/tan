package media

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

const (
	savedSearchPreviewSampleLimit = 4
	MaxSavedSearches              = 200
)

func validateAndBuildSavedSearchModel(id uuid.UUID, in SavedSearchInput) (*db.SavedSearch, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: name must not be empty", ErrInvalidSavedSearch)
	}
	if len([]rune(name)) > 120 {
		return nil, fmt.Errorf("%w: name must not exceed 120 characters", ErrInvalidSavedSearch)
	}
	tagged := strings.TrimSpace(in.Tagged)
	if tagged == "" {
		tagged = db.LibraryTaggedAll
	}
	if !db.IsValidLibraryTagged(tagged) {
		return nil, fmt.Errorf("%w: unsupported tagged filter %q", ErrInvalidSavedSearch, tagged)
	}
	groupBy := strings.TrimSpace(in.GroupBy)
	if groupBy == "" {
		groupBy = db.LibraryGroupNone
	}
	if !db.IsValidLibraryGroupBy(groupBy) {
		return nil, fmt.Errorf("%w: unsupported group_by %q", ErrInvalidSavedSearch, groupBy)
	}
	sortMode := strings.TrimSpace(in.Sort)
	if sortMode == "" {
		sortMode = db.LibrarySortNewest
	}
	if !db.IsValidLibrarySort(sortMode) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidSort, sortMode)
	}

	tags := normalizeDistinctTags(in.Tags)
	if tags == nil {
		tags = []string{}
	}
	excludeTags := normalizeDistinctTags(in.ExcludeTags)
	if excludeTags == nil {
		excludeTags = []string{}
	}

	return &db.SavedSearch{
		ID:            id,
		Name:          name,
		Tags:          tags,
		ExcludeTags:   excludeTags,
		Query:         strings.TrimSpace(in.Query),
		Tagged:        tagged,
		FavoritesOnly: in.FavoritesOnly,
		GroupBy:       groupBy,
		Sort:          sortMode,
	}, nil
}

func toSavedSearch(row db.SavedSearch, preview *db.SavedSearchPreview) SavedSearch {
	tags := row.Tags
	if tags == nil {
		tags = []string{}
	}
	excludeTags := row.ExcludeTags
	if excludeTags == nil {
		excludeTags = []string{}
	}
	out := SavedSearch{
		ID:            row.ID,
		Name:          row.Name,
		Tags:          tags,
		ExcludeTags:   excludeTags,
		Query:         row.Query,
		Tagged:        row.Tagged,
		FavoritesOnly: row.FavoritesOnly,
		GroupBy:       row.GroupBy,
		Sort:          row.Sort,
		Position:      row.Position,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}
	if preview != nil {
		cnt := preview.MatchCount
		out.MatchCount = &cnt
		samples := make([]SavedSearchSampleImage, 0, len(preview.SampleImages))
		for _, s := range preview.SampleImages {
			samples = append(samples, SavedSearchSampleImage{
				ID:        s.ID,
				ThumbHash: s.ThumbHash,
				Rating:    s.Rating,
			})
		}
		out.SampleImages = samples
	}
	return out
}

// ListSavedSearches returns saved search presets (optionally hydrated with match counts and preview samples)
// along with the total active favorite images count.
func (s *LibraryService) ListSavedSearches(ctx context.Context, includePreview, safeMode bool) (*SavedSearchListResult, error) {
	if s.savedSearchRepo == nil {
		return nil, errors.New("saved search repository is unavailable")
	}

	rows, err := s.savedSearchRepo.ListSavedSearches(ctx)
	if err != nil {
		return nil, err
	}

	favCount, err := s.repo.CountFavoriteImages(ctx, safeMode)
	if err != nil {
		return nil, err
	}

	items := make([]SavedSearch, 0, len(rows))
	for _, row := range rows {
		var preview *db.SavedSearchPreview
		if includePreview {
			preview, err = s.repo.PreviewLibraryFilter(ctx, db.LibraryFilter{
				Tags:          row.Tags,
				ExcludeTags:   row.ExcludeTags,
				Query:         row.Query,
				Tagged:        row.Tagged,
				FavoritesOnly: row.FavoritesOnly,
				GroupBy:       row.GroupBy,
				SafeMode:      safeMode,
				Sort:          row.Sort,
			}, savedSearchPreviewSampleLimit)
			if err != nil {
				return nil, err
			}
		}
		items = append(items, toSavedSearch(row, preview))
	}

	return &SavedSearchListResult{
		Items:          items,
		FavoritesCount: favCount,
	}, nil
}

// CreateSavedSearch validates and persists a new saved search preset.
func (s *LibraryService) CreateSavedSearch(ctx context.Context, in SavedSearchInput) (*SavedSearch, error) {
	if s.savedSearchRepo == nil {
		return nil, errors.New("saved search repository is unavailable")
	}
	model, err := validateAndBuildSavedSearchModel(uuid.Nil, in)
	if err != nil {
		return nil, err
	}
	existing, err := s.savedSearchRepo.ListSavedSearches(ctx)
	if err != nil {
		return nil, err
	}
	if len(existing) >= MaxSavedSearches {
		return nil, fmt.Errorf("%w: maximum of %d saved searches reached", ErrInvalidSavedSearch, MaxSavedSearches)
	}
	created, err := s.savedSearchRepo.CreateSavedSearch(ctx, model)
	if err != nil {
		if errors.Is(err, db.ErrSavedSearchLimitReached) {
			return nil, fmt.Errorf("%w: maximum of %d saved searches reached", ErrInvalidSavedSearch, MaxSavedSearches)
		}
		return nil, err
	}
	res := toSavedSearch(*created, nil)
	return &res, nil
}

// UpdateSavedSearch validates and updates an existing saved search preset.
func (s *LibraryService) UpdateSavedSearch(ctx context.Context, id uuid.UUID, in SavedSearchInput) (*SavedSearch, error) {
	if s.savedSearchRepo == nil {
		return nil, errors.New("saved search repository is unavailable")
	}
	model, err := validateAndBuildSavedSearchModel(id, in)
	if err != nil {
		return nil, err
	}
	updated, err := s.savedSearchRepo.UpdateSavedSearch(ctx, model)
	if err != nil {
		return nil, mapNotFoundDirect(err)
	}
	res := toSavedSearch(*updated, nil)
	return &res, nil
}

// DeleteSavedSearch deletes a saved search preset by ID.
func (s *LibraryService) DeleteSavedSearch(ctx context.Context, id uuid.UUID) error {
	if s.savedSearchRepo == nil {
		return errors.New("saved search repository is unavailable")
	}
	return mapNotFoundDirect(s.savedSearchRepo.DeleteSavedSearch(ctx, id))
}

// ReorderSavedSearches updates the ordering of saved search presets.
func (s *LibraryService) ReorderSavedSearches(ctx context.Context, orderedIDs []uuid.UUID) ([]SavedSearch, error) {
	if s.savedSearchRepo == nil {
		return nil, errors.New("saved search repository is unavailable")
	}
	if len(orderedIDs) == 0 {
		return nil, fmt.Errorf("%w: ids must not be empty", ErrInvalidSavedSearch)
	}
	rows, err := s.savedSearchRepo.ReorderSavedSearches(ctx, orderedIDs)
	if err != nil {
		return nil, err
	}
	items := make([]SavedSearch, 0, len(rows))
	for _, row := range rows {
		items = append(items, toSavedSearch(row, nil))
	}
	return items, nil
}
