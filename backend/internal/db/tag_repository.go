package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PredictedTagInput represents a tag produced by an automatic tagger model.
type PredictedTagInput struct {
	Name       string
	Category   string
	Confidence float32
}

// SaveAutoTaggingParams bundles the automatic tagging and embedding outputs for a single image.
type SaveAutoTaggingParams struct {
	ImageID   uuid.UUID
	ModelID   string
	Tags      []PredictedTagInput
	Embedding []float32
}

// TagRepository abstracts persistence for Danbooru tags, per-image tag edits, and embeddings.
type TagRepository interface {
	SaveAutoTaggingResult(ctx context.Context, params SaveAutoTaggingParams) error
	AddManualImageTag(ctx context.Context, imageID uuid.UUID, name, category string) error
	RemoveManualImageTag(ctx context.Context, imageID uuid.UUID, name, category string) error
	RemoveManualImageTagByID(ctx context.Context, imageID uuid.UUID, tagID int64) error
	ListImageTags(ctx context.Context, imageID uuid.UUID) ([]ImageTagWithDetails, error)
	HasImageEmbedding(ctx context.Context, imageID uuid.UUID) (bool, error)
	ListImageIDsMissingTagging(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
	ListImageIDsWithPreview(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
	ListTags(ctx context.Context, filter TagListFilter) (*TagListResult, error)
	UpdateTagCategory(ctx context.Context, tagID int64, category string) (*Tag, error)
}

// NormalizeTagName canonicalizes a user-supplied tag name by trimming, collapsing internal
// whitespace runs to underscores, and lowercasing.
func NormalizeTagName(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(strings.Join(fields, "_"))
}

// BunTagRepository implements TagRepository backed by PostgreSQL via Bun.
type BunTagRepository struct {
	db *bun.DB
}

var _ TagRepository = (*BunTagRepository)(nil)

// NewTagRepository returns a Bun-backed TagRepository.
func NewTagRepository(db *bun.DB) *BunTagRepository {
	return &BunTagRepository{db: db}
}

func (r *BunTagRepository) conn(ctx context.Context) bun.IDB {
	return connFromContext(ctx, r.db)
}

// FormatVector serializes a float32 slice into pgvector / VectorChord text representation.
func FormatVector(values []float32) (string, error) {
	if len(values) == 0 {
		return "", errors.New("embedding vector must not be empty")
	}
	var b strings.Builder
	b.Grow(len(values) * 10)
	b.WriteByte('[')
	for i, v := range values {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return "", fmt.Errorf("embedding vector contains non-finite value at index %d", i)
		}
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(v), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String(), nil
}

// SaveAutoTaggingResult persists model-generated tags and the image embedding inside a single transaction.
// It replaces existing automatic tags while preserving any manually added or manually deleted tags.
func (r *BunTagRepository) SaveAutoTaggingResult(ctx context.Context, params SaveAutoTaggingParams) error {
	if params.ImageID == uuid.Nil {
		return errors.New("image id is required")
	}
	if strings.TrimSpace(params.ModelID) == "" {
		return errors.New("model id is required")
	}
	vecLiteral, err := FormatVector(params.Embedding)
	if err != nil {
		return err
	}

	deduped := deduplicatePredictedTags(params.Tags)
	for _, t := range deduped {
		if !IsValidTagCategory(t.Category) {
			return fmt.Errorf("invalid tag category %q for tag %q", t.Category, t.Name)
		}
	}

	return runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
		exists, err := tx.NewSelect().
			Model((*Image)(nil)).
			Where("id = ?", params.ImageID).
			Exists(ctx)
		if err != nil {
			return fmt.Errorf("check image existence: %w", err)
		}
		if !exists {
			return ErrNotFound
		}

		if _, err := tx.NewDelete().
			Model((*ImageTag)(nil)).
			Where("image_id = ? AND source = ?", params.ImageID, TagSourceAuto).
			Exec(ctx); err != nil {
			return fmt.Errorf("clear previous auto tags: %w", err)
		}

		now := time.Now().UTC()
		if len(deduped) > 0 {
			tagModels := make([]Tag, len(deduped))
			for i, t := range deduped {
				tagModels[i] = Tag{
					Name:      t.Name,
					Category:  t.Category,
					CreatedAt: now,
					UpdatedAt: now,
				}
			}

			var upserted []struct {
				ID   int64  `bun:"id"`
				Name string `bun:"name"`
			}
			if err := tx.NewInsert().
				Model(&tagModels).
				On("CONFLICT (name) DO UPDATE").
				Set("category = EXCLUDED.category").
				Set("updated_at = EXCLUDED.updated_at").
				Returning("id, name").
				Scan(ctx, &upserted); err != nil {
				return fmt.Errorf("upsert tags: %w", err)
			}

			tagIDByName := make(map[string]int64, len(upserted))
			for _, u := range upserted {
				tagIDByName[u.Name] = u.ID
			}

			imageTags := make([]ImageTag, 0, len(deduped))
			for _, t := range deduped {
				id, ok := tagIDByName[t.Name]
				if !ok {
					return fmt.Errorf("missing tag id for %q after upsert", t.Name)
				}
				conf := t.Confidence
				imageTags = append(imageTags, ImageTag{
					ImageID:    params.ImageID,
					TagID:      id,
					Source:     TagSourceAuto,
					Confidence: &conf,
					CreatedAt:  now,
					UpdatedAt:  now,
				})
			}

			// ON CONFLICT DO NOTHING ensures manual_added and manual_removed rows are never overwritten.
			if _, err := tx.NewInsert().
				Model(&imageTags).
				On("CONFLICT (image_id, tag_id) DO NOTHING").
				Exec(ctx); err != nil {
				return fmt.Errorf("insert auto image_tags: %w", err)
			}
		}

		emb := &ImageEmbedding{
			ImageID:   params.ImageID,
			ModelID:   params.ModelID,
			Embedding: vecLiteral,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if _, err := tx.NewInsert().
			Model(emb).
			On("CONFLICT (image_id) DO UPDATE").
			Set("model_id = EXCLUDED.model_id").
			Set("embedding = EXCLUDED.embedding").
			Set("updated_at = EXCLUDED.updated_at").
			Exec(ctx); err != nil {
			return fmt.Errorf("upsert image embedding: %w", err)
		}

		return nil
	})
}

// AddManualImageTag attaches or overrides a tag on an image with source = manual_added.
// When category is empty, an existing tag's category is preserved and new tags default to general.
func (r *BunTagRepository) AddManualImageTag(ctx context.Context, imageID uuid.UUID, name, category string) error {
	name = NormalizeTagName(name)
	if name == "" {
		return errors.New("tag name must not be empty")
	}
	if category != "" && !IsValidTagCategory(category) {
		return fmt.Errorf("invalid tag category %q", category)
	}

	return runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
		exists, err := tx.NewSelect().
			Model((*Image)(nil)).
			Where("id = ?", imageID).
			Exists(ctx)
		if err != nil {
			return fmt.Errorf("check image existence: %w", err)
		}
		if !exists {
			return ErrNotFound
		}

		now := time.Now().UTC()
		tag := &Tag{
			Name:      name,
			Category:  category,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if tag.Category == "" {
			tag.Category = TagCategoryGeneral
		}
		q := tx.NewInsert().
			Model(tag).
			On("CONFLICT (name) DO UPDATE").
			Set("updated_at = EXCLUDED.updated_at")
		if category != "" {
			q = q.Set("category = EXCLUDED.category")
		}
		var tagID int64
		if err := q.Returning("id").Scan(ctx, &tagID); err != nil {
			return fmt.Errorf("upsert manual tag: %w", err)
		}

		if err := upsertManualImageTag(ctx, tx, imageID, tagID, TagSourceManualAdded, now); err != nil {
			return fmt.Errorf("upsert manual_added image_tag: %w", err)
		}
		return nil
	})
}

// RemoveManualImageTag records a manual_removed tombstone so automatic re-tagging never re-adds the tag.
func (r *BunTagRepository) RemoveManualImageTag(ctx context.Context, imageID uuid.UUID, name, category string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("tag name must not be empty")
	}
	if category != "" && !IsValidTagCategory(category) {
		return fmt.Errorf("invalid tag category %q", category)
	}

	return runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
		exists, err := tx.NewSelect().
			Model((*Image)(nil)).
			Where("id = ?", imageID).
			Exists(ctx)
		if err != nil {
			return fmt.Errorf("check image existence: %w", err)
		}
		if !exists {
			return ErrNotFound
		}

		now := time.Now().UTC()
		var tagID int64
		err = tx.NewSelect().
			Model((*Tag)(nil)).
			Column("id").
			Where("name = ?", name).
			Limit(1).
			Scan(ctx, &tagID)
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("lookup tag %q: %w", name, err)
			}
			if category == "" {
				category = TagCategoryGeneral
			}
			if err := tx.NewInsert().
				Model(&Tag{
					Name:      name,
					Category:  category,
					CreatedAt: now,
					UpdatedAt: now,
				}).
				On("CONFLICT (name) DO UPDATE").
				Set("updated_at = EXCLUDED.updated_at").
				Returning("id").
				Scan(ctx, &tagID); err != nil {
				return fmt.Errorf("insert tombstone tag: %w", err)
			}
		}

		if err := upsertManualImageTag(ctx, tx, imageID, tagID, TagSourceManualRemoved, now); err != nil {
			return fmt.Errorf("upsert manual_removed image_tag: %w", err)
		}
		return nil
	})
}

// ListImageTags returns all active tags (excluding manual_removed tombstones) for an image.
func (r *BunTagRepository) ListImageTags(ctx context.Context, imageID uuid.UUID) ([]ImageTagWithDetails, error) {
	var result []ImageTagWithDetails
	err := r.conn(ctx).NewSelect().
		TableExpr("image_tags AS it").
		ColumnExpr("t.id AS tag_id").
		ColumnExpr("t.name AS name").
		ColumnExpr("t.category AS category").
		ColumnExpr("it.source AS source").
		ColumnExpr("it.confidence AS confidence").
		ColumnExpr("it.created_at AS created_at").
		ColumnExpr("it.updated_at AS updated_at").
		Join("JOIN tags AS t ON t.id = it.tag_id").
		Where("it.image_id = ? AND it.source <> ?", imageID, TagSourceManualRemoved).
		OrderExpr("t.category ASC, it.confidence DESC NULLS LAST, t.name ASC").
		Scan(ctx, &result)
	if err != nil {
		return nil, fmt.Errorf("list image tags: %w", err)
	}
	return result, nil
}

// HasImageEmbedding reports whether an image already has a persisted embedding vector.
func (r *BunTagRepository) HasImageEmbedding(ctx context.Context, imageID uuid.UUID) (bool, error) {
	exists, err := r.conn(ctx).NewSelect().
		Model((*ImageEmbedding)(nil)).
		Where("image_id = ?", imageID).
		Exists(ctx)
	if err != nil {
		return false, fmt.Errorf("check image embedding: %w", err)
	}
	return exists, nil
}

// ListImageIDsMissingTagging returns a keyset-paginated batch of image IDs that have a preview variant
// but do not yet have a stored embedding vector.
func (r *BunTagRepository) ListImageIDsMissingTagging(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if limit <= 0 {
		limit = 500
	}

	var ids []uuid.UUID
	q := r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Column("i.id").
		Join("INNER JOIN image_variants AS iv ON iv.image_id = i.id AND iv.kind = ?", VariantKindPreview).
		Join("LEFT JOIN image_embeddings AS ie ON ie.image_id = i.id").
		Where("ie.image_id IS NULL").
		Order("i.id ASC").
		Limit(int64(limit))

	if afterID != nil && *afterID != uuid.Nil {
		q = q.Where("i.id > ?", *afterID)
	}

	if err := q.Scan(ctx, &ids); err != nil {
		return nil, fmt.Errorf("query untagged images: %w", err)
	}
	return ids, nil
}

// ListImageIDsWithPreview returns a keyset-paginated batch of all image IDs that have a preview variant.
func (r *BunTagRepository) ListImageIDsWithPreview(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if limit <= 0 {
		limit = 500
	}

	var ids []uuid.UUID
	q := r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Column("i.id").
		Join("INNER JOIN image_variants AS iv ON iv.image_id = i.id AND iv.kind = ?", VariantKindPreview).
		Order("i.id ASC").
		Limit(int64(limit))

	if afterID != nil && *afterID != uuid.Nil {
		q = q.Where("i.id > ?", *afterID)
	}

	if err := q.Scan(ctx, &ids); err != nil {
		return nil, fmt.Errorf("query preview images: %w", err)
	}
	return ids, nil
}

// RemoveManualImageTagByID records a manual_removed tombstone for an existing image and tag ID.
func (r *BunTagRepository) RemoveManualImageTagByID(ctx context.Context, imageID uuid.UUID, tagID int64) error {
	return runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
		imageExists, err := tx.NewSelect().
			Model((*Image)(nil)).
			Where("id = ?", imageID).
			Exists(ctx)
		if err != nil {
			return fmt.Errorf("check image existence: %w", err)
		}
		if !imageExists {
			return ErrNotFound
		}

		tagExists, err := tx.NewSelect().
			Model((*Tag)(nil)).
			Where("id = ?", tagID).
			Exists(ctx)
		if err != nil {
			return fmt.Errorf("check tag existence: %w", err)
		}
		if !tagExists {
			return ErrNotFound
		}

		if err := upsertManualImageTag(ctx, tx, imageID, tagID, TagSourceManualRemoved, time.Now().UTC()); err != nil {
			return fmt.Errorf("upsert manual_removed image_tag: %w", err)
		}
		return nil
	})
}

// ListTags returns paginated tags with active image counts, per-category totals, and optional sample image IDs.
func (r *BunTagRepository) ListTags(ctx context.Context, filter TagListFilter) (*TagListResult, error) {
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
		sortMode = TagSortCount
	}
	if filter.Category != "" && !IsValidTagCategory(filter.Category) {
		return nil, fmt.Errorf("invalid tag category %q", filter.Category)
	}

	conn := r.conn(ctx)
	statsCTE := conn.NewSelect().
		Model((*Tag)(nil)).
		ColumnExpr("t.id").
		ColumnExpr("t.name").
		ColumnExpr("t.category").
		ColumnExpr("t.created_at").
		ColumnExpr("t.updated_at").
		ColumnExpr("COUNT(it.image_id)::bigint AS image_count").
		Join("LEFT JOIN image_tags AS it ON it.tag_id = t.id AND it.source <> ?", TagSourceManualRemoved).
		Group("t.id")

	qTrimmed := strings.TrimSpace(filter.Query)
	qLower := strings.ToLower(qTrimmed)
	qNorm := NormalizeTagName(qTrimmed)
	var normNames []string
	for _, raw := range filter.Names {
		if norm := NormalizeTagName(raw); norm != "" {
			normNames = append(normNames, norm)
		}
	}

	applyBaseFilters := func(q *bun.SelectQuery) *bun.SelectQuery {
		if filter.OnlyUsed {
			q = q.Where("image_count > 0")
		}
		if qNorm != "" {
			normPattern := "%" + EscapeLikePattern(qNorm) + "%"
			rawPattern := "%" + EscapeLikePattern(qLower) + "%"
			q = q.Where(
				`(LOWER(name) LIKE ? ESCAPE '\' OR LOWER(REPLACE(name, '_', ' ')) LIKE ? ESCAPE '\')`,
				normPattern, rawPattern,
			)
		}
		if len(normNames) > 0 {
			q = q.Where("LOWER(name) IN (?)", bun.In(normNames))
		}
		return q
	}

	categoryCounts := make(map[string]int64, len(AllTagCategories))
	for _, cat := range AllTagCategories {
		categoryCounts[cat] = 0
	}

	var catRows []struct {
		Category string `bun:"category"`
		Count    int64  `bun:"count"`
	}
	catQ := applyBaseFilters(
		conn.NewSelect().
			With("tag_stats", statsCTE).
			Table("tag_stats").
			ColumnExpr("category").
			ColumnExpr("COUNT(*)::bigint AS count").
			Group("category"),
	)
	if err := catQ.Scan(ctx, &catRows); err != nil {
		return nil, fmt.Errorf("count tag categories: %w", err)
	}
	for _, row := range catRows {
		categoryCounts[row.Category] = row.Count
	}

	applyFiltered := func(q *bun.SelectQuery) *bun.SelectQuery {
		q = applyBaseFilters(q)
		if filter.Category != "" {
			q = q.Where("category = ?", filter.Category)
		}
		return q
	}

	totalCount, err := applyFiltered(
		conn.NewSelect().
			With("tag_stats", statsCTE).
			Table("tag_stats"),
	).Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("count filtered tags: %w", err)
	}

	pageQ := applyFiltered(
		conn.NewSelect().
			With("tag_stats", statsCTE).
			Table("tag_stats").
			Column("id", "name", "category", "image_count", "created_at", "updated_at"),
	)
	switch sortMode {
	case TagSortName:
		pageQ = pageQ.OrderExpr("LOWER(name) ASC, id ASC")
	case TagSortRecent:
		pageQ = pageQ.OrderExpr("updated_at DESC, id DESC")
	default:
		if qNorm != "" {
			prefixNorm := EscapeLikePattern(qNorm) + "%"
			prefixRaw := EscapeLikePattern(qLower) + "%"
			pageQ = pageQ.OrderExpr(
				`(LOWER(name) = ?) DESC, (LOWER(name) LIKE ? ESCAPE '\' OR LOWER(REPLACE(name, '_', ' ')) LIKE ? ESCAPE '\') DESC, image_count DESC, LOWER(name) ASC, id ASC`,
				qNorm, prefixNorm, prefixRaw,
			)
		} else {
			pageQ = pageQ.OrderExpr("image_count DESC, LOWER(name) ASC, id ASC")
		}
	}
	pageQ = pageQ.Limit(int64(limit + 1)).Offset(int64(offset))

	items := make([]TagWithStats, 0, min(limit, 32))
	if err := pageQ.Scan(ctx, &items); err != nil {
		return nil, fmt.Errorf("query tags: %w", err)
	}
	for i := range items {
		items[i].SampleImageIDs = []uuid.UUID{}
		items[i].SampleImages = []TagSampleImage{}
	}

	hasMore := false
	if len(items) > limit {
		hasMore = true
		items = items[:limit]
	}

	if filter.IncludeSamples && len(items) > 0 {
		tagIDs := make([]int64, len(items))
		idxByTagID := make(map[int64]int, len(items))
		for i, item := range items {
			tagIDs[i] = item.ID
			idxByTagID[item.ID] = i
		}

		ranked := conn.NewSelect().
			TableExpr("image_tags AS it").
			ColumnExpr("it.tag_id").
			ColumnExpr("it.image_id").
			ColumnExpr("i.thumbhash").
			ColumnExpr("ROW_NUMBER() OVER (PARTITION BY it.tag_id ORDER BY i.created_at DESC, i.id DESC) AS rn").
			Join("JOIN images AS i ON i.id = it.image_id").
			Where("it.tag_id IN (?) AND it.source <> ?", bun.In(tagIDs), TagSourceManualRemoved)

		var sampleRows []struct {
			TagID     int64     `bun:"tag_id"`
			ImageID   uuid.UUID `bun:"image_id"`
			ThumbHash *string   `bun:"thumbhash"`
		}
		if err := conn.NewSelect().
			TableExpr("(?) AS s", ranked).
			Column("tag_id", "image_id", "thumbhash").
			Where("rn <= 4").
			OrderExpr("tag_id ASC, rn ASC").
			Scan(ctx, &sampleRows); err != nil {
			return nil, fmt.Errorf("query tag samples: %w", err)
		}
		for _, sr := range sampleRows {
			if idx, ok := idxByTagID[sr.TagID]; ok {
				items[idx].SampleImageIDs = append(items[idx].SampleImageIDs, sr.ImageID)
				items[idx].SampleImages = append(items[idx].SampleImages, TagSampleImage{
					ID:        sr.ImageID,
					ThumbHash: sr.ThumbHash,
				})
			}
		}
	}

	return &TagListResult{
		Items:          items,
		TotalCount:     int64(totalCount),
		CategoryCounts: categoryCounts,
		HasMore:        hasMore,
	}, nil
}

// UpdateTagCategory changes a tag's category and returns the updated tag record.
func (r *BunTagRepository) UpdateTagCategory(ctx context.Context, tagID int64, category string) (*Tag, error) {
	if !IsValidTagCategory(category) {
		return nil, fmt.Errorf("invalid tag category %q", category)
	}

	var tag Tag
	err := r.conn(ctx).NewUpdate().
		Model(&tag).
		Set("category = ?", category).
		Set("updated_at = ?", time.Now().UTC()).
		Where("id = ?", tagID).
		Returning("*").
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("update tag category: %w", err)
	}
	return &tag, nil
}

func upsertManualImageTag(ctx context.Context, tx bun.IDB, imageID uuid.UUID, tagID int64, source string, now time.Time) error {
	_, err := tx.NewInsert().
		Model(&ImageTag{
			ImageID:    imageID,
			TagID:      tagID,
			Source:     source,
			Confidence: nil,
			CreatedAt:  now,
			UpdatedAt:  now,
		}).
		On("CONFLICT (image_id, tag_id) DO UPDATE").
		Set("source = EXCLUDED.source").
		Set("confidence = NULL").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx)
	return err
}

func deduplicatePredictedTags(tags []PredictedTagInput) []PredictedTagInput {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]int, len(tags))
	out := make([]PredictedTagInput, 0, len(tags))
	for _, t := range tags {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			continue
		}
		t.Name = name
		if idx, ok := seen[name]; ok {
			if t.Confidence > out[idx].Confidence {
				out[idx] = t
			}
			continue
		}
		seen[name] = len(out)
		out = append(out, t)
	}
	return out
}
