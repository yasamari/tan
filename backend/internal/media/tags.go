package media

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

// TagService coordinates global tag catalog queries and category updates.
type TagService struct {
	tagRepo db.TagRepository
}

// NewTagService constructs a TagService.
func NewTagService(tagRepo db.TagRepository) *TagService {
	return &TagService{tagRepo: tagRepo}
}

// ListTags returns paginated tags and per-category counts.
func (s *TagService) ListTags(ctx context.Context, filter TagListFilter) (*TagListResult, error) {
	if filter.Category != "" && !db.IsValidTagCategory(filter.Category) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidCategory, filter.Category)
	}
	res, err := s.tagRepo.ListTags(ctx, db.TagListFilter{
		Query:          filter.Query,
		Names:          filter.Names,
		Category:       filter.Category,
		Sort:           filter.Sort,
		OnlyUsed:       filter.OnlyUsed,
		IncludeSamples: filter.IncludeSamples,
		SafeMode:       filter.SafeMode,
		Limit:          filter.Limit,
		Offset:         filter.Offset,
	})
	if err != nil {
		return nil, mapNotFoundDirect(err)
	}
	items := make([]TagWithStats, 0, len(res.Items))
	for _, item := range res.Items {
		sampleImages := make([]TagSampleImage, 0, len(item.SampleImages))
		for _, sample := range item.SampleImages {
			sampleImages = append(sampleImages, TagSampleImage{ID: sample.ID, ThumbHash: sample.ThumbHash})
		}
		items = append(items, TagWithStats{
			ID:             item.ID,
			Name:           item.Name,
			Category:       item.Category,
			ImageCount:     item.ImageCount,
			Translations:   item.Translations,
			SampleImageIDs: item.SampleImageIDs,
			SampleImages:   sampleImages,
			CreatedAt:      item.CreatedAt,
			UpdatedAt:      item.UpdatedAt,
		})
	}
	return &TagListResult{
		Items:          items,
		TotalCount:     res.TotalCount,
		CategoryCounts: res.CategoryCounts,
		HasMore:        res.HasMore,
	}, nil
}

// UpdateTagCategory updates the category of an existing tag.
func (s *TagService) UpdateTagCategory(ctx context.Context, tagID int64, category string) (*Tag, error) {
	if !db.IsValidTagCategory(category) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidCategory, category)
	}
	updated, err := s.tagRepo.UpdateTagCategory(ctx, tagID, category)
	if err != nil {
		return nil, mapNotFoundDirect(err)
	}
	return &Tag{
		ID:        updated.ID,
		Name:      updated.Name,
		Category:  updated.Category,
		CreatedAt: updated.CreatedAt,
		UpdatedAt: updated.UpdatedAt,
	}, nil
}

// AddImageTag attaches a manual tag to an image and returns the updated active tag list.
func (s *TagService) AddImageTag(ctx context.Context, imageID uuid.UUID, name, category string) ([]ImageTag, error) {
	norm := db.NormalizeTagName(name)
	if norm == "" {
		return nil, ErrInvalidTag
	}
	if category != "" && !db.IsValidTagCategory(category) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidCategory, category)
	}
	if err := s.tagRepo.AddManualImageTag(ctx, imageID, norm, category); err != nil {
		return nil, mapNotFoundDirect(err)
	}
	tags, err := s.tagRepo.ListImageTags(ctx, imageID)
	if err != nil {
		return nil, mapNotFoundDirect(err)
	}
	return toImageTags(tags), nil
}

// RemoveImageTag suppresses a tag on an image by tag ID and returns the updated active tag list.
func (s *TagService) RemoveImageTag(ctx context.Context, imageID uuid.UUID, tagID int64) ([]ImageTag, error) {
	if err := s.tagRepo.RemoveManualImageTagByID(ctx, imageID, tagID); err != nil {
		return nil, mapNotFoundDirect(err)
	}
	tags, err := s.tagRepo.ListImageTags(ctx, imageID)
	if err != nil {
		return nil, mapNotFoundDirect(err)
	}
	return toImageTags(tags), nil
}

// BatchUpdateImageTags attaches addTags and/or suppresses removeTags across multiple active images.
func (s *TagService) BatchUpdateImageTags(
	ctx context.Context,
	imageIDs []uuid.UUID,
	addTags []BatchAddTag,
	removeTags []string,
) (int64, error) {
	uniqueIDs, err := normalizeBatchImageIDs(imageIDs)
	if err != nil {
		return 0, err
	}
	if len(addTags) == 0 && len(removeTags) == 0 {
		return 0, fmt.Errorf("%w: at least one tag to add or remove is required", ErrInvalidBatch)
	}

	addedNames := make(map[string]struct{}, len(addTags))
	repoAdds := make([]db.BatchTagAddInput, 0, len(addTags))
	for _, item := range addTags {
		norm := db.NormalizeTagName(item.Name)
		if norm == "" {
			return 0, ErrInvalidTag
		}
		if item.Category != "" && !db.IsValidTagCategory(item.Category) {
			return 0, fmt.Errorf("%w: %s", ErrInvalidCategory, item.Category)
		}
		addedNames[norm] = struct{}{}
		repoAdds = append(repoAdds, db.BatchTagAddInput{
			Name:     norm,
			Category: item.Category,
		})
	}

	repoRemoves := make([]string, 0, len(removeTags))
	for _, raw := range removeTags {
		norm := db.NormalizeTagName(raw)
		if norm == "" {
			return 0, ErrInvalidTag
		}
		if _, conflict := addedNames[norm]; conflict {
			return 0, fmt.Errorf("%w: tag %q cannot be both added and removed", ErrInvalidBatch, norm)
		}
		repoRemoves = append(repoRemoves, norm)
	}

	return s.tagRepo.BatchUpdateManualImageTags(ctx, uniqueIDs, repoAdds, repoRemoves)
}
