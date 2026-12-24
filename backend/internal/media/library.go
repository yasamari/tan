package media

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

// ListImagesParams defines filters, grouping, and keyset cursor pagination for library queries.
type ListImagesParams struct {
	Tags        []string
	ExcludeTags []string
	Query       string
	Tagged      string
	GroupBy     string
	PostID      *uuid.UUID
	SafeMode    bool
	Sort        string
	Seed        string
	Cursor      string
	Limit       int
}

// LibraryService coordinates library listing and similarity queries.
type LibraryService struct {
	repo db.ImageRepository
}

// NewLibraryService constructs a LibraryService.
func NewLibraryService(repo db.ImageRepository) *LibraryService {
	return &LibraryService{repo: repo}
}

// ListImages returns a paginated page of library images plus an opaque next cursor.
func (s *LibraryService) ListImages(ctx context.Context, params ListImagesParams) (*LibraryPage, string, error) {
	cursor, err := db.DecodeLibraryCursor(params.Cursor)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidCursor, err)
	}

	dbPage, err := s.repo.ListLibraryImages(ctx, db.LibraryFilter{
		Tags:        normalizeDistinctTags(params.Tags),
		ExcludeTags: normalizeDistinctTags(params.ExcludeTags),
		Query:       strings.TrimSpace(params.Query),
		Tagged:      params.Tagged,
		GroupBy:     params.GroupBy,
		PostID:      params.PostID,
		SafeMode:    params.SafeMode,
		Sort:        params.Sort,
		Seed:        strings.TrimSpace(params.Seed),
		Cursor:      cursor,
		Limit:       params.Limit,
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
