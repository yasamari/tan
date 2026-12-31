package media

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

// ListImagesParams defines filters and keyset cursor pagination for library queries.
type ListImagesParams struct {
	Tags          []string
	ExcludeTags   []string
	Query         string
	Tagged        string
	FavoritesOnly bool
	SafeMode      bool
	Sort          string
	Seed          string
	Cursor        string
	Limit         int
}

// LibraryService coordinates artwork/image listing, trash listing, saved searches, and similarity queries.
type LibraryService struct {
	repo            db.ImageRepository
	postRepo        db.PostRepository
	savedSearchRepo db.SavedSearchRepository
}

// NewLibraryService constructs a LibraryService.
func NewLibraryService(repo db.ImageRepository) *LibraryService {
	return &LibraryService{repo: repo}
}

// SetPostRepository attaches a PostRepository used to assemble artwork posts and sibling pages.
func (s *LibraryService) SetPostRepository(postRepo db.PostRepository) {
	s.postRepo = postRepo
}

// SetSavedSearchRepository attaches a SavedSearchRepository used to manage user search presets.
func (s *LibraryService) SetSavedSearchRepository(savedSearchRepo db.SavedSearchRepository) {
	s.savedSearchRepo = savedSearchRepo
}

// ListArtworks returns a paginated page of post-grouped artworks with their ordered pages and source posts.
func (s *LibraryService) ListArtworks(ctx context.Context, params ListImagesParams) (*ArtworkPage, string, error) {
	if params.Sort != "" && !db.IsValidLibrarySort(params.Sort) {
		return nil, "", fmt.Errorf("%w: %s", ErrInvalidSort, params.Sort)
	}
	cursor, err := db.DecodeLibraryCursor(params.Cursor)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidCursor, err)
	}

	dbPage, err := s.repo.ListLibraryImages(ctx, db.LibraryFilter{
		Tags:          normalizeDistinctTags(params.Tags),
		ExcludeTags:   normalizeDistinctTags(params.ExcludeTags),
		Query:         strings.TrimSpace(params.Query),
		Tagged:        params.Tagged,
		FavoritesOnly: params.FavoritesOnly,
		GroupBy:       db.LibraryGroupPost,
		SafeMode:      params.SafeMode,
		Sort:          params.Sort,
		Seed:          strings.TrimSpace(params.Seed),
		Cursor:        cursor,
		Limit:         params.Limit,
	})
	if err != nil {
		return nil, "", err
	}

	nextCursor, err := db.EncodeLibraryCursor(dbPage.NextCursor)
	if err != nil {
		return nil, "", err
	}

	if len(dbPage.Items) == 0 {
		return &ArtworkPage{Items: []ArtworkSummary{}}, nextCursor, nil
	}

	coverIDs := make([]uuid.UUID, 0, len(dbPage.Items))
	itemsByID := make(map[uuid.UUID]db.LibraryImageItem, len(dbPage.Items))
	for _, item := range dbPage.Items {
		coverIDs = append(coverIDs, item.ID)
		itemsByID[item.ID] = item
	}

	var postsByCover map[uuid.UUID][]db.ImagePostDetail
	if s.postRepo != nil {
		postsByCover, err = s.postRepo.ListImagePostsByImageIDs(ctx, coverIDs)
		if err != nil {
			return nil, "", fmt.Errorf("load artwork posts: %w", err)
		}
	}

	extraPageIDs := make([]uuid.UUID, 0)
	seenExtra := make(map[uuid.UUID]struct{})
	for _, cover := range dbPage.Items {
		for _, p := range selectPrimaryPostPages(postsByCover[cover.ID]) {
			if _, ok := itemsByID[p.ID]; ok {
				continue
			}
			if _, dup := seenExtra[p.ID]; dup {
				continue
			}
			seenExtra[p.ID] = struct{}{}
			extraPageIDs = append(extraPageIDs, p.ID)
		}
	}

	if len(extraPageIDs) > 0 {
		extraItems, err := s.repo.ListLibraryItemsByIDs(ctx, extraPageIDs)
		if err != nil {
			return nil, "", fmt.Errorf("load artwork sibling page summaries: %w", err)
		}
		for id, item := range extraItems {
			itemsByID[id] = item
		}
	}

	artworks := make([]ArtworkSummary, 0, len(dbPage.Items))
	for _, cover := range dbPage.Items {
		rawPosts := postsByCover[cover.ID]
		primaryPages := selectPrimaryPostPages(rawPosts)
		pages := make([]ArtworkPageSummary, 0, max(1, len(primaryPages)))
		hasCover := false
		for _, p := range primaryPages {
			item, ok := itemsByID[p.ID]
			if !ok {
				continue
			}
			pages = append(pages, toArtworkPageSummaryFromLibraryItem(item, p.PageIndex))
			if p.ID == cover.ID {
				hasCover = true
			}
		}
		if !hasCover {
			pageIdx := 0
			if cover.PageIndex != nil {
				pageIdx = *cover.PageIndex
			}
			pages = append([]ArtworkPageSummary{toArtworkPageSummaryFromLibraryItem(cover, pageIdx)}, pages...)
		}

		artworks = append(artworks, ArtworkSummary{
			ID:    cover.ID,
			Pages: pages,
			Posts: toArtworkPosts(rawPosts),
		})
	}

	return &ArtworkPage{Items: artworks}, nextCursor, nil
}

// ListImages returns a paginated flat page of individual library images plus an opaque next cursor.
func (s *LibraryService) ListImages(ctx context.Context, params ListImagesParams) (*LibraryPage, string, error) {
	if params.Sort != "" && !db.IsValidLibrarySort(params.Sort) {
		return nil, "", fmt.Errorf("%w: %s", ErrInvalidSort, params.Sort)
	}
	cursor, err := db.DecodeLibraryCursor(params.Cursor)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidCursor, err)
	}

	dbPage, err := s.repo.ListLibraryImages(ctx, db.LibraryFilter{
		Tags:          normalizeDistinctTags(params.Tags),
		ExcludeTags:   normalizeDistinctTags(params.ExcludeTags),
		Query:         strings.TrimSpace(params.Query),
		Tagged:        params.Tagged,
		FavoritesOnly: params.FavoritesOnly,
		GroupBy:       db.LibraryGroupNone,
		SafeMode:      params.SafeMode,
		Sort:          params.Sort,
		Seed:          strings.TrimSpace(params.Seed),
		Cursor:        cursor,
		Limit:         params.Limit,
	})
	if err != nil {
		return nil, "", err
	}

	nextCursor, err := db.EncodeLibraryCursor(dbPage.NextCursor)
	if err != nil {
		return nil, "", err
	}
	items := make([]ImageSummary, 0, len(dbPage.Items))
	for _, item := range dbPage.Items {
		items = append(items, toImageSummary(item))
	}
	return &LibraryPage{Items: items}, nextCursor, nil
}

// ListTrashedImages returns a paginated page of trashed images, total trashed count, and next cursor.
func (s *LibraryService) ListTrashedImages(ctx context.Context, reason, cursorRaw string, limit int) (*TrashPage, string, error) {
	cursor, err := db.DecodeTrashCursor(cursorRaw)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidCursor, err)
	}

	dbPage, err := s.repo.ListTrashedImages(ctx, db.TrashFilter{
		Reason: reason,
		Cursor: cursor,
		Limit:  limit,
	})
	if err != nil {
		return nil, "", err
	}

	nextCursor, err := db.EncodeTrashCursor(dbPage.NextCursor)
	if err != nil {
		return nil, "", err
	}
	items := make([]TrashedImage, 0, len(dbPage.Items))
	for _, item := range dbPage.Items {
		items = append(items, TrashedImage{
			ImageSummary:  toImageSummary(item.LibraryImageItem),
			DeletedAt:     item.DeletedAt,
			DeletedReason: item.DeletedReason,
		})
	}
	return &TrashPage{
		Items:      items,
		TotalCount: dbPage.TotalCount,
	}, nextCursor, nil
}

// ListSimilarImages returns visually similar images for imageID.
func (s *LibraryService) ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int, safeMode bool) (*SimilarImagesResult, error) {
	items, hasEmbedding, err := s.repo.ListSimilarImages(ctx, imageID, limit, safeMode)
	if err != nil {
		if mapped := mapNotFoundDirect(err); mapped != err {
			return nil, mapped
		}
		return nil, err
	}
	out := make([]SimilarImage, 0, len(items))
	for _, item := range items {
		out = append(out, SimilarImage{
			ImageSummary: toImageSummary(item.LibraryImageItem),
			Similarity:   item.Similarity,
		})
	}
	return &SimilarImagesResult{Items: out, HasEmbedding: hasEmbedding}, nil
}

func normalizeDistinctTags(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		norm := db.NormalizeTagName(entry)
		if norm == "" {
			continue
		}
		if _, exists := seen[norm]; exists {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}
