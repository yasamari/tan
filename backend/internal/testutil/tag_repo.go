package testutil

import (
	"context"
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
	mu         sync.Mutex
	nextTagID  int64
	tagsByName map[string]db.Tag
	tagsByID   map[int64]db.Tag
	imageTags  map[uuid.UUID]map[int64]db.ImageTag
	embeddings map[uuid.UUID]db.ImageEmbedding
	imageRepo  *MemoryImageRepo
	Err        error
}

// NewMemoryTagRepo creates a MemoryTagRepo optionally backed by imageRepo for missing/preview queries.
func NewMemoryTagRepo(imageRepo *MemoryImageRepo) *MemoryTagRepo {
	return &MemoryTagRepo{
		nextTagID:  1,
		tagsByName: make(map[string]db.Tag),
		tagsByID:   make(map[int64]db.Tag),
		imageTags:  make(map[uuid.UUID]map[int64]db.ImageTag),
		embeddings: make(map[uuid.UUID]db.ImageEmbedding),
		imageRepo:  imageRepo,
	}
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
		if _, err := m.imageRepo.GetImageByID(context.Background(), params.ImageID); err != nil {
			return err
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
	for _, pt := range params.Tags {
		name := strings.TrimSpace(pt.Name)
		if name == "" {
			continue
		}
		tag := m.upsertTagLocked(name, pt.Category)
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

func (m *MemoryTagRepo) AddManualImageTag(_ context.Context, imageID uuid.UUID, name, category string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	tag := m.upsertTagLocked(strings.TrimSpace(name), category)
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

func (m *MemoryTagRepo) RemoveManualImageTag(_ context.Context, imageID uuid.UUID, name, category string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	tag := m.upsertTagLocked(strings.TrimSpace(name), category)
	perImage := m.imageTags[imageID]
	if perImage == nil {
		perImage = make(map[int64]db.ImageTag)
		m.imageTags[imageID] = perImage
	}
	now := time.Now().UTC()
	perImage[tag.ID] = db.ImageTag{
		ImageID:   imageID,
		TagID:     tag.ID,
		Source:    db.TagSourceManualRemoved,
		CreatedAt: now,
		UpdatedAt: now,
	}
	return nil
}

func (m *MemoryTagRepo) ListImageTags(_ context.Context, imageID uuid.UUID) ([]db.ImageTagWithDetails, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	perImage := m.imageTags[imageID]
	out := make([]db.ImageTagWithDetails, 0, len(perImage))
	for _, it := range perImage {
		if it.Source == db.TagSourceManualRemoved {
			continue
		}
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
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (m *MemoryTagRepo) HasImageEmbedding(_ context.Context, imageID uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.embeddings[imageID]
	return ok, nil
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
