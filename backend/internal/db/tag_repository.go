package db

import (
	"context"
	"database/sql"
	"encoding/json"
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

// EmbeddingModelStats summarizes which model IDs produced stored image embeddings.
type EmbeddingModelStats struct {
	TotalCount    int64
	MismatchCount int64
	ModelIDs      []string
}

// TagRepository abstracts persistence for Danbooru tags, per-image tag edits, and embeddings.
type TagRepository interface {
	SaveAutoTaggingResult(ctx context.Context, params SaveAutoTaggingParams) error
	AddManualImageTag(ctx context.Context, imageID uuid.UUID, name, category string) error
	RemoveManualImageTagByID(ctx context.Context, imageID uuid.UUID, tagID int64) error
	ListImageTags(ctx context.Context, imageID uuid.UUID) ([]ImageTagWithDetails, error)
	HasImageEmbedding(ctx context.Context, imageID uuid.UUID) (bool, error)
	GetEmbeddingModelStats(ctx context.Context, currentModelID string) (*EmbeddingModelStats, error)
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
			Where("id = ? AND deleted_at IS NULL", params.ImageID).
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
			Where("id = ? AND deleted_at IS NULL", imageID).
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

// ListImageTags returns// ListImageTags returns all active tags (excluding manual_removed tombstones) for an image.
func (r *BunTagRepository) ListImageTags(ctx context.Context, imageID uuid.UUID) ([]ImageTagWithDetails, error) {
	var result []ImageTagWithDetails
	err := r.conn(ctx).NewSelect().
		TableExpr("image_tags AS it").
		ColumnExpr("t.id AS tag_id").
		ColumnExpr("t.name AS name").
		ColumnExpr("t.category AS category").
		ColumnExpr("it.source AS source").
		ColumnExpr("it.confidence AS confidence").
		ColumnExpr(`COALESCE((
			SELECT jsonb_object_agg(tt.lang, tt.label)
			FROM tag_translations AS tt
			WHERE tt.tag_name = LOWER(t.name)
		), '{}'::jsonb) AS translations`).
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

// GetEmbeddingModelStats summarizes stored embeddings and how many were generated by a model
// different from currentModelID.
func (r *BunTagRepository) GetEmbeddingModelStats(ctx context.Context, currentModelID string) (*EmbeddingModelStats, error) {
	type modelCountRow struct {
		ModelID string `bun:"model_id"`
		Count   int64  `bun:"count"`
	}
	var rows []modelCountRow
	err := r.conn(ctx).NewSelect().
		TableExpr("image_embeddings AS ie").
		Column("ie.model_id").
		ColumnExpr("COUNT(*) AS count").
		Join("JOIN images AS i ON i.id = ie.image_id").
		Where("i.deleted_at IS NULL").
		Group("ie.model_id").
		OrderExpr("ie.model_id ASC").
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("query embedding model stats: %w", err)
	}

	stats := &EmbeddingModelStats{
		ModelIDs: make([]string, 0, len(rows)),
	}
	for _, row := range rows {
		stats.TotalCount += row.Count
		stats.ModelIDs = append(stats.ModelIDs, row.ModelID)
		if currentModelID != "" && row.ModelID != currentModelID {
			stats.MismatchCount += row.Count
		}
	}
	return stats, nil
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
		Where("i.deleted_at IS NULL AND ie.image_id IS NULL").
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
		Where("i.deleted_at IS NULL").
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
			Where("id = ? AND deleted_at IS NULL", imageID).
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

	qTrimmed := strings.TrimSpace(filter.Query)
	qLower := strings.ToLower(qTrimmed)
	qNorm := NormalizeTagName(qTrimmed)
	normPattern := "%" + EscapeLikePattern(qNorm) + "%"
	rawPattern := "%" + EscapeLikePattern(qLower) + "%"
	var normNames []string
	for _, raw := range filter.Names {
		if norm := NormalizeTagName(raw); norm != "" {
			normNames = append(normNames, norm)
		}
	}

	var sql strings.Builder
	args := make([]any, 0, 16)
	sql.WriteString(`WITH tag_stats AS MATERIALIZED (
  SELECT t.id, t.name, t.category, t.created_at, t.updated_at,
         COUNT(i.id)::bigint AS image_count
  FROM tags AS t
  LEFT JOIN image_tags AS it ON it.tag_id = t.id AND it.source <> ?
  LEFT JOIN images AS i ON i.id = it.image_id AND i.deleted_at IS NULL
  GROUP BY t.id
),
base AS MATERIALIZED (
  SELECT * FROM tag_stats
  WHERE TRUE`)
	args = append(args, TagSourceManualRemoved)
	if filter.OnlyUsed {
		sql.WriteString(` AND image_count > 0`)
	}
	if qNorm != "" {
		sql.WriteString(` AND (
			name &@ ?
			OR LOWER(name) LIKE ? ESCAPE '\'
			OR LOWER(REPLACE(name, '_', ' ')) LIKE ? ESCAPE '\'
			OR EXISTS (
				SELECT 1 FROM tag_translations AS tt
				WHERE tt.tag_name = LOWER(tag_stats.name) AND tt.label &@ ?
			)
			OR EXISTS (
				SELECT 1 FROM tag_search_aliases AS tsa
				WHERE tsa.tag_name = LOWER(tag_stats.name) AND tsa.terms &@ ?
			)
		)`)
		args = append(args, qTrimmed, normPattern, rawPattern, qTrimmed, qTrimmed)
	}
	if len(normNames) > 0 {
		sql.WriteString(` AND LOWER(name) IN (?)`)
		args = append(args, bun.In(normNames))
	}
	sql.WriteString(`
),
filtered AS MATERIALIZED (
  SELECT * FROM base`)
	if filter.Category != "" {
		sql.WriteString(` WHERE category = ?`)
		args = append(args, filter.Category)
	}
	sql.WriteString(`
)
`)

	orderSQL := "LOWER(name) ASC, id ASC"
	if sortMode == TagSortRecent {
		orderSQL = "updated_at DESC, id DESC"
	} else if sortMode != TagSortName {
		if qNorm != "" {
			prefixNorm := EscapeLikePattern(qNorm) + "%"
			prefixRaw := EscapeLikePattern(qLower) + "%"
			orderSQL = `(LOWER(name) = ?) DESC, (LOWER(name) LIKE ? ESCAPE '\' OR LOWER(REPLACE(name, '_', ' ')) LIKE ? ESCAPE '\') DESC, image_count DESC, LOWER(name) ASC, id ASC`
			args = append(args, qNorm, prefixNorm, prefixRaw)
		} else {
			orderSQL = "image_count DESC, LOWER(name) ASC, id ASC"
		}
	}
	// The ORDER BY clause is used both for row numbering and for materialized row order.
	sql.WriteString(`,
ordered AS MATERIALIZED (
  SELECT f.*, ROW_NUMBER() OVER (ORDER BY `)
	sql.WriteString(orderSQL)
	sql.WriteString(`) AS ord
  FROM filtered AS f
  ORDER BY `)
	sql.WriteString(orderSQL)
	sql.WriteString(` LIMIT ? OFFSET ?
)`)
	if sortMode != TagSortRecent && sortMode != TagSortName && qNorm != "" {
		args = append(args, args[len(args)-3], args[len(args)-2], args[len(args)-1])
	}
	args = append(args, limit+1, offset)

	sql.WriteString(`
SELECT
  COALESCE((
    SELECT jsonb_object_agg(category, cnt)
    FROM (SELECT category, COUNT(*)::bigint AS cnt FROM base GROUP BY category) AS cc
  ), '{}'::jsonb) AS category_counts,
  (SELECT COUNT(*)::bigint FROM filtered) AS total_count,
  COALESCE((
    SELECT jsonb_agg(
      jsonb_build_object(
        'id', o.id,
        'name', o.name,
        'category', o.category,
        'image_count', o.image_count,
        'translations', COALESCE((
          SELECT jsonb_object_agg(tt.lang, tt.label)
          FROM tag_translations AS tt
          WHERE tt.tag_name = LOWER(o.name)
        ), '{}'::jsonb),
        'created_at', o.created_at,
        'updated_at', o.updated_at,
        'sample_images', `)
	if filter.IncludeSamples {
		sql.WriteString(`COALESCE((
          SELECT jsonb_agg(jsonb_build_object('id', s.image_id, 'thumbhash', s.thumbhash) ORDER BY s.rn)
          FROM (
            SELECT it.image_id, i.thumbhash,
                   ROW_NUMBER() OVER (ORDER BY i.created_at DESC, i.id DESC) AS rn
            FROM image_tags AS it
            JOIN images AS i ON i.id = it.image_id
            WHERE it.tag_id = o.id AND it.source <> ? AND i.deleted_at IS NULL
            ORDER BY i.created_at DESC, i.id DESC
            LIMIT 4
          ) AS s
        ), '[]'::jsonb)`)
		args = append(args, TagSourceManualRemoved)
	} else {
		sql.WriteString(`'[]'::jsonb`)
	}
	sql.WriteString(`
      ) ORDER BY o.ord
    )
    FROM ordered AS o
  ), '[]'::jsonb) AS items`)

	var row struct {
		CategoryCounts []byte `bun:"category_counts"`
		TotalCount     int64  `bun:"total_count"`
		Items          []byte `bun:"items"`
	}
	if err := r.conn(ctx).NewRaw(sql.String(), args...).Scan(ctx, &row); err != nil {
		return nil, fmt.Errorf("query tags: %w", err)
	}

	categoryCounts := make(map[string]int64, len(AllTagCategories))
	for _, cat := range AllTagCategories {
		categoryCounts[cat] = 0
	}
	if len(row.CategoryCounts) > 0 {
		var counts map[string]int64
		if err := json.Unmarshal(row.CategoryCounts, &counts); err != nil {
			return nil, fmt.Errorf("decode tag category counts: %w", err)
		}
		for cat, cnt := range counts {
			categoryCounts[cat] = cnt
		}
	}

	var rawItems []struct {
		ID           int64             `json:"id"`
		Name         string            `json:"name"`
		Category     string            `json:"category"`
		ImageCount   int64             `json:"image_count"`
		Translations map[string]string `json:"translations"`
		CreatedAt    time.Time         `json:"created_at"`
		UpdatedAt    time.Time         `json:"updated_at"`
		SampleImages []struct {
			ID        uuid.UUID `json:"id"`
			ThumbHash *string   `json:"thumbhash"`
		} `json:"sample_images"`
	}
	if len(row.Items) > 0 {
		if err := json.Unmarshal(row.Items, &rawItems); err != nil {
			return nil, fmt.Errorf("decode tags: %w", err)
		}
	}

	hasMore := len(rawItems) > limit
	if hasMore {
		rawItems = rawItems[:limit]
	}
	items := make([]TagWithStats, 0, len(rawItems))
	for _, it := range rawItems {
		sampleIDs := make([]uuid.UUID, 0, len(it.SampleImages))
		sampleImages := make([]TagSampleImage, 0, len(it.SampleImages))
		for _, s := range it.SampleImages {
			sampleIDs = append(sampleIDs, s.ID)
			sampleImages = append(sampleImages, TagSampleImage{ID: s.ID, ThumbHash: s.ThumbHash})
		}
		items = append(items, TagWithStats{
			ID:             it.ID,
			Name:           it.Name,
			Category:       it.Category,
			ImageCount:     it.ImageCount,
			Translations:   it.Translations,
			SampleImageIDs: sampleIDs,
			SampleImages:   sampleImages,
			CreatedAt:      it.CreatedAt,
			UpdatedAt:      it.UpdatedAt,
		})
	}

	return &TagListResult{
		Items:          items,
		TotalCount:     row.TotalCount,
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
		name := NormalizeTagName(t.Name)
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
