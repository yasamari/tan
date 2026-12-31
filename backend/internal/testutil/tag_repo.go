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

var _ db.TagRepository = (*MemoryTagRepo)(nil)

// MemoryTagRepo is an in-memory thread-safe db.TagRepository fake for unit tests.
type MemoryTagRepo struct {
	mu           sync.Mutex
	nextTagID    int64
	tagsByName   map[string]db.Tag
	tagsByID     map[int64]db.Tag
	imageTags    map[uuid.UUID]map[int64]db.ImageTag
	suppressions map[uuid.UUID]map[int64]struct{}
	embeddings   map[uuid.UUID]db.ImageEmbedding
	imageRepo    *MemoryImageRepo
	Err          error
}

// NewMemoryTagRepo creates a MemoryTagRepo optionally backed by imageRepo for missing/preview queries.
func NewMemoryTagRepo(imageRepo *MemoryImageRepo) *MemoryTagRepo {
	m := &MemoryTagRepo{
		nextTagID:    1,
		tagsByName:   make(map[string]db.Tag),
		tagsByID:     make(map[int64]db.Tag),
		imageTags:    make(map[uuid.UUID]map[int64]db.ImageTag),
		suppressions: make(map[uuid.UUID]map[int64]struct{}),
		embeddings:   make(map[uuid.UUID]db.ImageEmbedding),
		imageRepo:    imageRepo,
	}
	if imageRepo != nil {
		imageRepo.AttachTagRepo(m)
	}
	return m
}

func (m *MemoryTagRepo) deleteImageData(imageID uuid.UUID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.imageTags, imageID)
	delete(m.suppressions, imageID)
	delete(m.embeddings, imageID)
}

func (m *MemoryTagRepo) allEmbeddings() map[uuid.UUID]db.ImageEmbedding {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[uuid.UUID]db.ImageEmbedding, len(m.embeddings))
	for k, v := range m.embeddings {
		out[k] = v
	}
	return out
}

func (m *MemoryTagRepo) upsertTagLocked(name, category string) db.Tag {
	now := time.Now().UTC()
	if existing, ok := m.tagsByName[name]; ok {
		if category != "" {
			existing.Category = category
		}
		existing.UpdatedAt = now
		m.tagsByName[name] = existing
		m.tagsByID[existing.ID] = existing
		return existing
	}
	if category == "" {
		category = db.TagCategoryGeneral
	}
	t := db.Tag{
		ID:        m.nextTagID,
		Name:      name,
		Category:  category,
		CreatedAt: now,
		UpdatedAt: now,
	}
	m.nextTagID++
	m.tagsByName[name] = t
	m.tagsByID[t.ID] = t
	return t
}

func (m *MemoryTagRepo) SaveAutoTaggingResult(_ context.Context, params db.SaveAutoTaggingParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	vecLiteral, err := db.FormatVector(params.Embedding)
	if err != nil {
		return err
	}
	if m.imageRepo != nil {
		img, err := m.imageRepo.GetImageByID(context.Background(), params.ImageID)
		if err != nil {
			return err
		}
		if img.DeletedAt != nil {
			return db.ErrNotFound
		}
	}

	perImage := m.imageTags[params.ImageID]
	if perImage == nil {
		perImage = make(map[int64]db.ImageTag)
		m.imageTags[params.ImageID] = perImage
	}

	// Remove previous automatic tags while keeping manual_added and manual_removed.
	for tagID, it := range perImage {
		if it.Source == db.TagSourceAuto {
			delete(perImage, tagID)
		}
	}

	now := time.Now().UTC()
	sup := m.suppressions[params.ImageID]
	for _, pt := range params.Tags {
		name := db.NormalizeTagName(pt.Name)
		if name == "" {
			continue
		}
		tag := m.upsertTagLocked(name, pt.Category)
		if _, isSuppressed := sup[tag.ID]; isSuppressed {
			continue
		}
		if _, exists := perImage[tag.ID]; exists {
			continue
		}
		conf := pt.Confidence
		perImage[tag.ID] = db.ImageTag{
			ImageID:    params.ImageID,
			TagID:      tag.ID,
			Source:     db.TagSourceAuto,
			Confidence: &conf,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
	}

	m.embeddings[params.ImageID] = db.ImageEmbedding{
		ImageID:   params.ImageID,
		ModelID:   params.ModelID,
		Embedding: vecLiteral,
		CreatedAt: now,
		UpdatedAt: now,
	}
	return nil
}

func (m *MemoryTagRepo) SaveSourceTags(ctx context.Context, imageID uuid.UUID, source string, tags []db.PredictedTagInput) error {
	return m.writeSourceTags(ctx, imageID, source, tags, true)
}

func (m *MemoryTagRepo) AddSourceTags(ctx context.Context, imageID uuid.UUID, source string, tags []db.PredictedTagInput) error {
	return m.writeSourceTags(ctx, imageID, source, tags, false)
}

func (m *MemoryTagRepo) writeSourceTags(_ context.Context, imageID uuid.UUID, source string, tags []db.PredictedTagInput, replace bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	if m.imageRepo != nil {
		img, err := m.imageRepo.GetImageByID(context.Background(), imageID)
		if err != nil {
			return err
		}
		if img.DeletedAt != nil {
			return db.ErrNotFound
		}
	}

	perImage := m.imageTags[imageID]
	if perImage == nil {
		perImage = make(map[int64]db.ImageTag)
		m.imageTags[imageID] = perImage
	}

	if replace {
		for tagID, it := range perImage {
			if it.Source == source {
				delete(perImage, tagID)
			}
		}
	}

	sup := m.suppressions[imageID]
	now := time.Now().UTC()
	for _, pt := range tags {
		var tag db.Tag
		if pt.TagID > 0 {
			existing, ok := m.tagsByID[pt.TagID]
			if !ok {
				continue
			}
			tag = existing
		} else {
			name := db.NormalizeTagName(pt.Name)
			if name == "" {
				continue
			}
			tag = m.upsertTagLocked(name, pt.Category)
		}
		if _, isSuppressed := sup[tag.ID]; isSuppressed {
			continue
		}
		if _, exists := perImage[tag.ID]; exists {
			continue
		}
		var conf *float32
		if pt.Confidence > 0 {
			c := pt.Confidence
			conf = &c
		}
		perImage[tag.ID] = db.ImageTag{
			ImageID:    imageID,
			TagID:      tag.ID,
			Source:     source,
			Confidence: conf,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
	}
	return nil
}

func (m *MemoryTagRepo) AddManualImageTag(_ context.Context, imageID uuid.UUID, name, category string) error {
	name = db.NormalizeTagName(name)
	if name == "" {
		return fmt.Errorf("tag name must not be empty")
	}
	if category != "" && !db.IsValidTagCategory(category) {
		return fmt.Errorf("invalid tag category %q", category)
	}
	if m.imageRepo != nil {
		img, err := m.imageRepo.GetImageByID(context.Background(), imageID)
		if err != nil {
			return err
		}
		if img.DeletedAt != nil {
			return db.ErrNotFound
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	tag := m.upsertTagLocked(name, category)
	if sup := m.suppressions[imageID]; sup != nil {
		delete(sup, tag.ID)
	}
	perImage := m.imageTags[imageID]
	if perImage == nil {
		perImage = make(map[int64]db.ImageTag)
		m.imageTags[imageID] = perImage
	}
	now := time.Now().UTC()
	perImage[tag.ID] = db.ImageTag{
		ImageID:   imageID,
		TagID:     tag.ID,
		Source:    db.TagSourceManualAdded,
		CreatedAt: now,
		UpdatedAt: now,
	}
	return nil
}

func (m *MemoryTagRepo) RemoveManualImageTagByID(_ context.Context, imageID uuid.UUID, tagID int64) error {
	if m.imageRepo != nil {
		img, err := m.imageRepo.GetImageByID(context.Background(), imageID)
		if err != nil {
			return err
		}
		if img.DeletedAt != nil {
			return db.ErrNotFound
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	if _, ok := m.tagsByID[tagID]; !ok {
		return db.ErrNotFound
	}
	if perImage := m.imageTags[imageID]; perImage != nil {
		delete(perImage, tagID)
	}
	sup := m.suppressions[imageID]
	if sup == nil {
		sup = make(map[int64]struct{})
		m.suppressions[imageID] = sup
	}
	sup[tagID] = struct{}{}
	return nil
}

func (m *MemoryTagRepo) BatchUpdateManualImageTags(
	_ context.Context,
	imageIDs []uuid.UUID,
	addTags []db.BatchTagAddInput,
	removeTagNames []string,
) (int64, error) {
	addByName := make(map[string]string, len(addTags))
	for _, item := range addTags {
		norm := db.NormalizeTagName(item.Name)
		if norm == "" {
			return 0, fmt.Errorf("tag name must not be empty")
		}
		if item.Category != "" && !db.IsValidTagCategory(item.Category) {
			return 0, fmt.Errorf("invalid tag category %q", item.Category)
		}
		if existing, ok := addByName[norm]; !ok || item.Category != "" {
			if item.Category != "" {
				addByName[norm] = item.Category
			} else {
				addByName[norm] = existing
			}
		}
	}

	removeNames := make([]string, 0, len(removeTagNames))
	seenRemove := make(map[string]struct{}, len(removeTagNames))
	for _, raw := range removeTagNames {
		norm := db.NormalizeTagName(raw)
		if norm == "" {
			return 0, fmt.Errorf("tag name must not be empty")
		}
		if _, conflict := addByName[norm]; conflict {
			return 0, fmt.Errorf("cannot add and remove the same tag %q in one batch", norm)
		}
		if _, dup := seenRemove[norm]; !dup {
			seenRemove[norm] = struct{}{}
			removeNames = append(removeNames, norm)
		}
	}

	seenImg := make(map[uuid.UUID]struct{}, len(imageIDs))
	activeIDs := make([]uuid.UUID, 0, len(imageIDs))
	for _, id := range imageIDs {
		if id == uuid.Nil {
			continue
		}
		if _, dup := seenImg[id]; dup {
			continue
		}
		seenImg[id] = struct{}{}
		if m.imageRepo != nil {
			img, err := m.imageRepo.GetImageByID(context.Background(), id)
			if err != nil || img.DeletedAt != nil {
				continue
			}
		}
		activeIDs = append(activeIDs, id)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return 0, m.Err
	}
	if len(activeIDs) == 0 {
		return 0, nil
	}

	now := time.Now().UTC()
	for name, cat := range addByName {
		tag := m.upsertTagLocked(name, cat)
		for _, imgID := range activeIDs {
			if sup := m.suppressions[imgID]; sup != nil {
				delete(sup, tag.ID)
			}
			perImage := m.imageTags[imgID]
			if perImage == nil {
				perImage = make(map[int64]db.ImageTag)
				m.imageTags[imgID] = perImage
			}
			perImage[tag.ID] = db.ImageTag{
				ImageID:   imgID,
				TagID:     tag.ID,
				Source:    db.TagSourceManualAdded,
				CreatedAt: now,
				UpdatedAt: now,
			}
		}
	}

	for _, name := range removeNames {
		tag, exists := m.tagsByName[name]
		if !exists {
			tag = m.upsertTagLocked(name, db.TagCategoryGeneral)
		}
		for _, imgID := range activeIDs {
			if perImage := m.imageTags[imgID]; perImage != nil {
				delete(perImage, tag.ID)
			}
			sup := m.suppressions[imgID]
			if sup == nil {
				sup = make(map[int64]struct{})
				m.suppressions[imgID] = sup
			}
			sup[tag.ID] = struct{}{}
		}
	}
	return int64(len(activeIDs)), nil
}

func (m *MemoryTagRepo) ListImageTags(_ context.Context, imageID uuid.UUID) ([]db.ImageTagWithDetails, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	perImage := m.imageTags[imageID]
	out := make([]db.ImageTagWithDetails, 0, len(perImage))
	for _, it := range perImage {
		tag := m.tagsByID[it.TagID]
		out = append(out, db.ImageTagWithDetails{
			TagID:      tag.ID,
			Name:       tag.Name,
			Category:   tag.Category,
			Source:     it.Source,
			Confidence: it.Confidence,
			CreatedAt:  it.CreatedAt,
			UpdatedAt:  it.UpdatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		var ci, cj float32
		if out[i].Confidence != nil {
			ci = *out[i].Confidence
		}
		if out[j].Confidence != nil {
			cj = *out[j].Confidence
		}
		if ci != cj {
			return ci > cj
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (m *MemoryTagRepo) ListImageTagsByImageIDs(ctx context.Context, imageIDs []uuid.UUID) (map[uuid.UUID][]db.ImageTagWithDetails, error) {
	out := make(map[uuid.UUID][]db.ImageTagWithDetails, len(imageIDs))
	for _, id := range imageIDs {
		tags, err := m.ListImageTags(ctx, id)
		if err != nil {
			return nil, err
		}
		if len(tags) > 0 {
			out[id] = tags
		}
	}
	return out, nil
}

func (m *MemoryTagRepo) HasImageEmbedding(_ context.Context, imageID uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.embeddings[imageID]
	return ok, nil
}

func (m *MemoryTagRepo) ListImageIDsWithEmbeddings(_ context.Context, imageIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[uuid.UUID]bool, len(imageIDs))
	for _, id := range imageIDs {
		if _, ok := m.embeddings[id]; ok {
			out[id] = true
		}
	}
	return out, nil
}

func (m *MemoryTagRepo) GetEmbeddingModelStats(_ context.Context, currentModelID string) (*db.EmbeddingModelStats, error) {
	activeIDs := map[uuid.UUID]struct{}{}
	hasRepo := m.imageRepo != nil
	if hasRepo {
		for _, img := range m.imageRepo.Images() {
			if img.DeletedAt == nil {
				activeIDs[img.ID] = struct{}{}
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := make(map[string]struct{})
	stats := &db.EmbeddingModelStats{
		ModelIDs: make([]string, 0),
	}
	for id, e := range m.embeddings {
		if hasRepo {
			if _, ok := activeIDs[id]; !ok {
				continue
			}
		}
		stats.TotalCount++
		if _, ok := seen[e.ModelID]; !ok {
			seen[e.ModelID] = struct{}{}
			stats.ModelIDs = append(stats.ModelIDs, e.ModelID)
		}
		if currentModelID != "" && e.ModelID != currentModelID {
			stats.MismatchCount++
		}
	}
	sort.Strings(stats.ModelIDs)
	return stats, nil
}

func (m *MemoryTagRepo) GetEmbedding(imageID uuid.UUID) (db.ImageEmbedding, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.embeddings[imageID]
	return e, ok
}

func (m *MemoryTagRepo) ListImageIDsMissingTagging(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	return m.listPreviewIDs(ctx, afterID, limit, true)
}

func (m *MemoryTagRepo) ListImageIDsWithPreview(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	return m.listPreviewIDs(ctx, afterID, limit, false)
}

func (m *MemoryTagRepo) listPreviewIDs(ctx context.Context, afterID *uuid.UUID, limit int, onlyMissing bool) ([]uuid.UUID, error) {
	if m.imageRepo == nil {
		return nil, nil
	}
	allImages := m.imageRepo.Images()
	sort.Slice(allImages, func(i, j int) bool {
		return allImages[i].ID.String() < allImages[j].ID.String()
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []uuid.UUID
	for _, img := range allImages {
		if img.DeletedAt != nil {
			continue
		}
		if afterID != nil && *afterID != uuid.Nil && img.ID.String() <= afterID.String() {
			continue
		}
		if _, err := m.imageRepo.GetImageVariant(ctx, img.ID, db.VariantKindPreview); err != nil {
			continue
		}
		if onlyMissing {
			if _, ok := m.embeddings[img.ID]; ok {
				continue
			}
		}
		ids = append(ids, img.ID)
		if limit > 0 && len(ids) >= limit {
			break
		}
	}
	return ids, nil
}

func (m *MemoryTagRepo) ListTags(_ context.Context, filter db.TagListFilter) (*db.TagListResult, error) {
	if filter.Category != "" && !db.IsValidTagCategory(filter.Category) {
		return nil, fmt.Errorf("invalid tag category %q", filter.Category)
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	sortMode := filter.Sort
	if sortMode == "" {
		sortMode = db.TagSortCount
	}

	imageMeta := make(map[uuid.UUID]*db.Image)
	if m.imageRepo != nil {
		for _, img := range m.imageRepo.Images() {
			imageMeta[img.ID] = img
		}
	}

	m.mu.Lock()
	if m.Err != nil {
		err := m.Err
		m.mu.Unlock()
		return nil, err
	}

	imagesByTag := make(map[int64][]uuid.UUID)
	for imgID, perImg := range m.imageTags {
		if m.imageRepo != nil {
			img, ok := imageMeta[imgID]
			if !ok || img.DeletedAt != nil {
				continue
			}
		}
		for tagID := range perImg {
			imagesByTag[tagID] = append(imagesByTag[tagID], imgID)
		}
	}

	q := strings.TrimSpace(filter.Query)
	qLower := strings.ToLower(q)
	qNorm := db.NormalizeTagName(q)

	var nameFilterSet map[string]struct{}
	if len(filter.Names) > 0 {
		for _, raw := range filter.Names {
			if norm := db.NormalizeTagName(raw); norm != "" {
				if nameFilterSet == nil {
					nameFilterSet = make(map[string]struct{}, len(filter.Names))
				}
				nameFilterSet[norm] = struct{}{}
			}
		}
	}

	categoryCounts := make(map[string]int64, len(db.AllTagCategories))
	for _, cat := range db.AllTagCategories {
		categoryCounts[cat] = 0
	}

	var matched []db.TagWithStats
	for _, tag := range m.tagsByID {
		imgIDs := imagesByTag[tag.ID]
		imgCount := int64(len(imgIDs))
		if filter.OnlyUsed && imgCount == 0 {
			continue
		}
		if nameFilterSet != nil {
			if _, ok := nameFilterSet[strings.ToLower(tag.Name)]; !ok {
				continue
			}
		}
		if qNorm != "" {
			nameLower := strings.ToLower(tag.Name)
			nameSpaced := strings.ReplaceAll(nameLower, "_", " ")
			if !strings.Contains(nameLower, qNorm) && !strings.Contains(nameSpaced, qLower) {
				continue
			}
		}

		categoryCounts[tag.Category]++

		if filter.Category != "" && tag.Category != filter.Category {
			continue
		}

		var samples []uuid.UUID
		sampleImages := []db.TagSampleImage{}
		if filter.IncludeSamples && len(imgIDs) > 0 {
			sortedIDs := append([]uuid.UUID(nil), imgIDs...)
			sort.Slice(sortedIDs, func(i, j int) bool {
				ai, aok := imageMeta[sortedIDs[i]]
				bi, bok := imageMeta[sortedIDs[j]]
				if aok && bok && !ai.CreatedAt.Equal(bi.CreatedAt) {
					return ai.CreatedAt.After(bi.CreatedAt)
				}
				return sortedIDs[i].String() > sortedIDs[j].String()
			})
			if len(sortedIDs) > 4 {
				sortedIDs = sortedIDs[:4]
			}
			samples = sortedIDs
			sampleImages = make([]db.TagSampleImage, 0, len(sortedIDs))
			for _, sid := range sortedIDs {
				var thumbHash *string
				if img, ok := imageMeta[sid]; ok && img.ThumbHash != nil {
					cp := *img.ThumbHash
					thumbHash = &cp
				}
				sampleImages = append(sampleImages, db.TagSampleImage{
					ID:        sid,
					ThumbHash: thumbHash,
				})
			}
		} else {
			samples = []uuid.UUID{}
		}

		matched = append(matched, db.TagWithStats{
			ID:             tag.ID,
			Name:           tag.Name,
			Category:       tag.Category,
			ImageCount:     imgCount,
			SampleImageIDs: samples,
			SampleImages:   sampleImages,
			CreatedAt:      tag.CreatedAt,
			UpdatedAt:      tag.UpdatedAt,
		})
	}
	m.mu.Unlock()

	sort.Slice(matched, func(i, j int) bool {
		a, b := matched[i], matched[j]
		switch sortMode {
		case db.TagSortName:
			al, bl := strings.ToLower(a.Name), strings.ToLower(b.Name)
			if al != bl {
				return al < bl
			}
			return a.ID < b.ID
		case db.TagSortRecent:
			if !a.UpdatedAt.Equal(b.UpdatedAt) {
				return a.UpdatedAt.After(b.UpdatedAt)
			}
			return a.ID > b.ID
		default:
			if qNorm != "" {
				al, bl := strings.ToLower(a.Name), strings.ToLower(b.Name)
				aExact, bExact := al == qNorm, bl == qNorm
				if aExact != bExact {
					return aExact
				}
				aPref := strings.HasPrefix(al, qNorm) || strings.HasPrefix(strings.ReplaceAll(al, "_", " "), qLower)
				bPref := strings.HasPrefix(bl, qNorm) || strings.HasPrefix(strings.ReplaceAll(bl, "_", " "), qLower)
				if aPref != bPref {
					return aPref
				}
			}
			if a.ImageCount != b.ImageCount {
				return a.ImageCount > b.ImageCount
			}
			al, bl := strings.ToLower(a.Name), strings.ToLower(b.Name)
			if al != bl {
				return al < bl
			}
			return a.ID < b.ID
		}
	})

	totalCount := int64(len(matched))
	if offset >= len(matched) {
		return &db.TagListResult{
			Items:          []db.TagWithStats{},
			TotalCount:     totalCount,
			CategoryCounts: categoryCounts,
			HasMore:        false,
		}, nil
	}

	end := offset + limit
	hasMore := false
	if end < len(matched) {
		hasMore = true
	} else {
		end = len(matched)
	}
	return &db.TagListResult{
		Items:          matched[offset:end],
		TotalCount:     totalCount,
		CategoryCounts: categoryCounts,
		HasMore:        hasMore,
	}, nil
}

func (m *MemoryTagRepo) UpdateTagCategory(_ context.Context, tagID int64, category string) (*db.Tag, error) {
	if !db.IsValidTagCategory(category) {
		return nil, fmt.Errorf("invalid tag category %q", category)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	tag, ok := m.tagsByID[tagID]
	if !ok {
		return nil, db.ErrNotFound
	}
	tag.Category = category
	tag.UpdatedAt = time.Now().UTC()
	m.tagsByID[tagID] = tag
	m.tagsByName[tag.Name] = tag
	cp := tag
	return &cp, nil
}
