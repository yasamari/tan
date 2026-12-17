package db

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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

// BunTagRepository implements TagRepository backed by PostgreSQL via Bun and pgxpool.
type BunTagRepository struct {
	db   *bun.DB
	pool *pgxpool.Pool
}

var _ TagRepository = (*BunTagRepository)(nil)

// NewTagRepository returns a PostgreSQL-backed TagRepository.
func NewTagRepository(db *bun.DB, pool *pgxpool.Pool) *BunTagRepository {
	return &BunTagRepository{db: db, pool: pool}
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
	if r.pool == nil {
		return errors.New("pgx pool is required to save auto tagging result")
	}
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

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tag save tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM images WHERE id = $1)`, params.ImageID).Scan(&exists); err != nil {
		return fmt.Errorf("check image existence: %w", err)
	}
	if !exists {
		return ErrNotFound
	}

	if _, err := tx.Exec(ctx, `
		DELETE FROM image_tags
		WHERE image_id = $1 AND source = $2
	`, params.ImageID, TagSourceAuto); err != nil {
		return fmt.Errorf("clear previous auto tags: %w", err)
	}

	if len(deduped) > 0 {
		names := make([]string, len(deduped))
		categories := make([]string, len(deduped))
		for i, t := range deduped {
			names[i] = t.Name
			categories[i] = t.Category
		}

		rows, err := tx.Query(ctx, `
			INSERT INTO tags (name, category, created_at, updated_at)
			SELECT u.name, u.category, NOW(), NOW()
			FROM UNNEST($1::text[], $2::text[]) AS u(name, category)
			ON CONFLICT (name) DO UPDATE SET
				category = EXCLUDED.category,
				updated_at = NOW()
			RETURNING id, name
		`, names, categories)
		if err != nil {
			return fmt.Errorf("upsert tags: %w", err)
		}

		tagIDByName := make(map[string]int64, len(deduped))
		for rows.Next() {
			var (
				id   int64
				name string
			)
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return fmt.Errorf("scan upserted tag: %w", err)
			}
			tagIDByName[name] = id
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("iterate upserted tags: %w", err)
		}
		rows.Close()

		tagIDs := make([]int64, 0, len(deduped))
		confidences := make([]float32, 0, len(deduped))
		for _, t := range deduped {
			id, ok := tagIDByName[t.Name]
			if !ok {
				return fmt.Errorf("missing tag id for %q after upsert", t.Name)
			}
			tagIDs = append(tagIDs, id)
			confidences = append(confidences, t.Confidence)
		}

		// ON CONFLICT DO NOTHING ensures manual_added and manual_removed rows are never overwritten.
		if _, err := tx.Exec(ctx, `
			INSERT INTO image_tags (image_id, tag_id, source, confidence, created_at, updated_at)
			SELECT $1, u.tag_id, $2, u.confidence, NOW(), NOW()
			FROM UNNEST($3::bigint[], $4::real[]) AS u(tag_id, confidence)
			ON CONFLICT (image_id, tag_id) DO NOTHING
		`, params.ImageID, TagSourceAuto, tagIDs, confidences); err != nil {
			return fmt.Errorf("insert auto image_tags: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO image_embeddings (image_id, model_id, embedding, created_at, updated_at)
		VALUES ($1, $2, $3::vector, NOW(), NOW())
		ON CONFLICT (image_id) DO UPDATE SET
			model_id = EXCLUDED.model_id,
			embedding = EXCLUDED.embedding,
			updated_at = NOW()
	`, params.ImageID, params.ModelID, vecLiteral); err != nil {
		return fmt.Errorf("upsert image embedding: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tag save tx: %w", err)
	}
	return nil
}

// AddManualImageTag attaches or overrides a tag on an image with source = manual_added.
// When category is empty, an existing tag's category is preserved and new tags default to general.
func (r *BunTagRepository) AddManualImageTag(ctx context.Context, imageID uuid.UUID, name, category string) error {
	if r.pool == nil {
		return errors.New("pgx pool is required to add manual tag")
	}
	name = NormalizeTagName(name)
	if name == "" {
		return errors.New("tag name must not be empty")
	}
	if category != "" && !IsValidTagCategory(category) {
		return fmt.Errorf("invalid tag category %q", category)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin manual add tag tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM images WHERE id = $1)`, imageID).Scan(&exists); err != nil {
		return fmt.Errorf("check image existence: %w", err)
	}
	if !exists {
		return ErrNotFound
	}

	var tagID int64
	if category == "" {
		err = tx.QueryRow(ctx, `
			INSERT INTO tags (name, category, created_at, updated_at)
			VALUES ($1, $2, NOW(), NOW())
			ON CONFLICT (name) DO UPDATE SET
				updated_at = NOW()
			RETURNING id
		`, name, TagCategoryGeneral).Scan(&tagID)
	} else {
		err = tx.QueryRow(ctx, `
			INSERT INTO tags (name, category, created_at, updated_at)
			VALUES ($1, $2, NOW(), NOW())
			ON CONFLICT (name) DO UPDATE SET
				category = EXCLUDED.category,
				updated_at = NOW()
			RETURNING id
		`, name, category).Scan(&tagID)
	}
	if err != nil {
		return fmt.Errorf("upsert manual tag: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO image_tags (image_id, tag_id, source, confidence, created_at, updated_at)
		VALUES ($1, $2, $3, NULL, NOW(), NOW())
		ON CONFLICT (image_id, tag_id) DO UPDATE SET
			source = EXCLUDED.source,
			confidence = NULL,
			updated_at = NOW()
	`, imageID, tagID, TagSourceManualAdded); err != nil {
		return fmt.Errorf("upsert manual_added image_tag: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit manual add tag tx: %w", err)
	}
	return nil
}

// RemoveManualImageTag records a manual_removed tombstone so automatic re-tagging never re-adds the tag.
func (r *BunTagRepository) RemoveManualImageTag(ctx context.Context, imageID uuid.UUID, name, category string) error {
	if r.pool == nil {
		return errors.New("pgx pool is required to remove manual tag")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("tag name must not be empty")
	}
	if category != "" && !IsValidTagCategory(category) {
		return fmt.Errorf("invalid tag category %q", category)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin manual remove tag tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM images WHERE id = $1)`, imageID).Scan(&exists); err != nil {
		return fmt.Errorf("check image existence: %w", err)
	}
	if !exists {
		return ErrNotFound
	}

	var tagID int64
	err = tx.QueryRow(ctx, `SELECT id FROM tags WHERE name = $1`, name).Scan(&tagID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lookup tag %q: %w", name, err)
		}
		if category == "" {
			category = TagCategoryGeneral
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO tags (name, category, created_at, updated_at)
			VALUES ($1, $2, NOW(), NOW())
			ON CONFLICT (name) DO UPDATE SET updated_at = NOW()
			RETURNING id
		`, name, category).Scan(&tagID); err != nil {
			return fmt.Errorf("insert tombstone tag: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO image_tags (image_id, tag_id, source, confidence, created_at, updated_at)
		VALUES ($1, $2, $3, NULL, NOW(), NOW())
		ON CONFLICT (image_id, tag_id) DO UPDATE SET
			source = EXCLUDED.source,
			confidence = NULL,
			updated_at = NOW()
	`, imageID, tagID, TagSourceManualRemoved); err != nil {
		return fmt.Errorf("upsert manual_removed image_tag: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit manual remove tag tx: %w", err)
	}
	return nil
}

// ListImageTags returns all active tags (excluding manual_removed tombstones) for an image.
func (r *BunTagRepository) ListImageTags(ctx context.Context, imageID uuid.UUID) ([]ImageTagWithDetails, error) {
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to list image tags")
	}
	rows, err := r.pool.Query(ctx, `
		SELECT t.id, t.name, t.category, it.source, it.confidence, it.created_at, it.updated_at
		FROM image_tags it
		JOIN tags t ON t.id = it.tag_id
		WHERE it.image_id = $1 AND it.source <> $2
		ORDER BY t.category ASC, it.confidence DESC NULLS LAST, t.name ASC
	`, imageID, TagSourceManualRemoved)
	if err != nil {
		return nil, fmt.Errorf("list image tags: %w", err)
	}
	defer rows.Close()

	var result []ImageTagWithDetails
	for rows.Next() {
		var item ImageTagWithDetails
		if err := rows.Scan(
			&item.TagID,
			&item.Name,
			&item.Category,
			&item.Source,
			&item.Confidence,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan image tag: %w", err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate image tags: %w", err)
	}
	return result, nil
}

// HasImageEmbedding reports whether an image already has a persisted embedding vector.
func (r *BunTagRepository) HasImageEmbedding(ctx context.Context, imageID uuid.UUID) (bool, error) {
	if r.pool == nil {
		return false, errors.New("pgx pool is required to check image embedding")
	}
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM image_embeddings WHERE image_id = $1)`, imageID).Scan(&exists); err != nil {
		return false, fmt.Errorf("check image embedding: %w", err)
	}
	return exists, nil
}

// ListImageIDsMissingTagging returns a keyset-paginated batch of image IDs that have a preview variant
// but do not yet have a stored embedding vector.
func (r *BunTagRepository) ListImageIDsMissingTagging(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to list untagged images")
	}
	if limit <= 0 {
		limit = 500
	}

	var cursor any
	if afterID != nil && *afterID != uuid.Nil {
		cursor = *afterID
	}

	rows, err := r.pool.Query(ctx, `
		SELECT i.id
		FROM images i
		INNER JOIN image_variants iv ON iv.image_id = i.id AND iv.kind = $1
		LEFT JOIN image_embeddings ie ON ie.image_id = i.id
		WHERE ie.image_id IS NULL
			AND ($2::uuid IS NULL OR i.id > $2)
		ORDER BY i.id ASC
		LIMIT $3
	`, VariantKindPreview, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("query untagged images: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

// ListImageIDsWithPreview returns a keyset-paginated batch of all image IDs that have a preview variant.
func (r *BunTagRepository) ListImageIDsWithPreview(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to list preview images")
	}
	if limit <= 0 {
		limit = 500
	}

	var cursor any
	if afterID != nil && *afterID != uuid.Nil {
		cursor = *afterID
	}

	rows, err := r.pool.Query(ctx, `
		SELECT i.id
		FROM images i
		INNER JOIN image_variants iv ON iv.image_id = i.id AND iv.kind = $1
		WHERE ($2::uuid IS NULL OR i.id > $2)
		ORDER BY i.id ASC
		LIMIT $3
	`, VariantKindPreview, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("query preview images: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

// RemoveManualImageTagByID records a manual_removed tombstone for an existing image and tag ID.
func (r *BunTagRepository) RemoveManualImageTagByID(ctx context.Context, imageID uuid.UUID, tagID int64) error {
	if r.pool == nil {
		return errors.New("pgx pool is required to remove manual tag")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin manual remove tag by id tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var imageExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM images WHERE id = $1)`, imageID).Scan(&imageExists); err != nil {
		return fmt.Errorf("check image existence: %w", err)
	}
	if !imageExists {
		return ErrNotFound
	}

	var tagExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tags WHERE id = $1)`, tagID).Scan(&tagExists); err != nil {
		return fmt.Errorf("check tag existence: %w", err)
	}
	if !tagExists {
		return ErrNotFound
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO image_tags (image_id, tag_id, source, confidence, created_at, updated_at)
		VALUES ($1, $2, $3, NULL, NOW(), NOW())
		ON CONFLICT (image_id, tag_id) DO UPDATE SET
			source = EXCLUDED.source,
			confidence = NULL,
			updated_at = NOW()
	`, imageID, tagID, TagSourceManualRemoved); err != nil {
		return fmt.Errorf("upsert manual_removed image_tag: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit manual remove tag by id tx: %w", err)
	}
	return nil
}

// ListTags returns paginated tags with active image counts, per-category totals, and optional sample image IDs.
func (r *BunTagRepository) ListTags(ctx context.Context, filter TagListFilter) (*TagListResult, error) {
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to list tags")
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
		sortMode = TagSortCount
	}
	if filter.Category != "" && !IsValidTagCategory(filter.Category) {
		return nil, fmt.Errorf("invalid tag category %q", filter.Category)
	}

	const tagStatsCTE = `
		WITH tag_stats AS (
			SELECT
				t.id,
				t.name,
				t.category,
				t.created_at,
				t.updated_at,
				COUNT(it.image_id)::bigint AS image_count
			FROM tags t
			LEFT JOIN image_tags it ON it.tag_id = t.id AND it.source <> '` + TagSourceManualRemoved + `'
			GROUP BY t.id
		)
	`

	var (
		baseClauses []string
		baseArgs    []any
	)
	if filter.OnlyUsed {
		baseClauses = append(baseClauses, "image_count > 0")
	}

	q := strings.TrimSpace(filter.Query)
	qLower := strings.ToLower(q)
	qNorm := NormalizeTagName(q)
	if qNorm != "" {
		normPattern := "%" + EscapeLikePattern(qNorm) + "%"
		rawPattern := "%" + EscapeLikePattern(qLower) + "%"
		baseArgs = append(baseArgs, normPattern, rawPattern)
		baseClauses = append(baseClauses, fmt.Sprintf(
			`(LOWER(name) LIKE $%d ESCAPE '\' OR LOWER(REPLACE(name, '_', ' ')) LIKE $%d ESCAPE '\')`,
			len(baseArgs)-1, len(baseArgs),
		))
	}
	if len(filter.Names) > 0 {
		normNames := make([]string, 0, len(filter.Names))
		for _, raw := range filter.Names {
			if norm := NormalizeTagName(raw); norm != "" {
				normNames = append(normNames, norm)
			}
		}
		if len(normNames) > 0 {
			baseArgs = append(baseArgs, normNames)
			baseClauses = append(baseClauses, fmt.Sprintf("LOWER(name) = ANY($%d)", len(baseArgs)))
		}
	}

	baseWhereSQL := ""
	if len(baseClauses) > 0 {
		baseWhereSQL = " WHERE " + strings.Join(baseClauses, " AND ")
	}

	categoryCounts := make(map[string]int64, len(AllTagCategories))
	for _, cat := range AllTagCategories {
		categoryCounts[cat] = 0
	}

	catRows, err := r.pool.Query(ctx, tagStatsCTE+`
		SELECT category, COUNT(*)::bigint
		FROM tag_stats`+baseWhereSQL+`
		GROUP BY category
	`, baseArgs...)
	if err != nil {
		return nil, fmt.Errorf("count tag categories: %w", err)
	}
	for catRows.Next() {
		var (
			cat string
			cnt int64
		)
		if err := catRows.Scan(&cat, &cnt); err != nil {
			catRows.Close()
			return nil, fmt.Errorf("scan tag category count: %w", err)
		}
		categoryCounts[cat] = cnt
	}
	if err := catRows.Err(); err != nil {
		catRows.Close()
		return nil, fmt.Errorf("iterate tag category counts: %w", err)
	}
	catRows.Close()

	filteredClauses := append([]string(nil), baseClauses...)
	filteredArgs := append([]any(nil), baseArgs...)
	if filter.Category != "" {
		filteredArgs = append(filteredArgs, filter.Category)
		filteredClauses = append(filteredClauses, fmt.Sprintf("category = $%d", len(filteredArgs)))
	}

	filteredWhereSQL := ""
	if len(filteredClauses) > 0 {
		filteredWhereSQL = " WHERE " + strings.Join(filteredClauses, " AND ")
	}

	var totalCount int64
	if err := r.pool.QueryRow(ctx, tagStatsCTE+`
		SELECT COUNT(*) FROM tag_stats`+filteredWhereSQL,
		filteredArgs...,
	).Scan(&totalCount); err != nil {
		return nil, fmt.Errorf("count filtered tags: %w", err)
	}

	pageArgs := append([]any(nil), filteredArgs...)
	var orderSQL string
	switch sortMode {
	case TagSortName:
		orderSQL = "LOWER(name) ASC, id ASC"
	case TagSortRecent:
		orderSQL = "updated_at DESC, id DESC"
	default:
		if qNorm != "" {
			prefixNorm := EscapeLikePattern(qNorm) + "%"
			prefixRaw := EscapeLikePattern(qLower) + "%"
			pageArgs = append(pageArgs, qNorm, prefixNorm, prefixRaw)
			exactIdx := len(pageArgs) - 2
			prefNormIdx := len(pageArgs) - 1
			prefRawIdx := len(pageArgs)
			orderSQL = fmt.Sprintf(
				`(LOWER(name) = $%d) DESC, (LOWER(name) LIKE $%d ESCAPE '\' OR LOWER(REPLACE(name, '_', ' ')) LIKE $%d ESCAPE '\') DESC, image_count DESC, LOWER(name) ASC, id ASC`,
				exactIdx, prefNormIdx, prefRawIdx,
			)
		} else {
			orderSQL = "image_count DESC, LOWER(name) ASC, id ASC"
		}
	}

	pageArgs = append(pageArgs, limit+1, offset)
	limitIdx := len(pageArgs) - 1
	offsetIdx := len(pageArgs)

	rows, err := r.pool.Query(ctx, tagStatsCTE+fmt.Sprintf(`
		SELECT id, name, category, image_count, created_at, updated_at
		FROM tag_stats%s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, filteredWhereSQL, orderSQL, limitIdx, offsetIdx), pageArgs...)
	if err != nil {
		return nil, fmt.Errorf("query tags: %w", err)
	}
	defer rows.Close()

	items := make([]TagWithStats, 0, min(limit, 32))
	for rows.Next() {
		var item TagWithStats
		if err := rows.Scan(
			&item.ID,
			&item.Name,
			&item.Category,
			&item.ImageCount,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan tag: %w", err)
		}
		item.SampleImageIDs = []uuid.UUID{}
		item.SampleImages = []TagSampleImage{}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tags: %w", err)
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

		sampleRows, err := r.pool.Query(ctx, `
			SELECT tag_id, image_id, thumbhash
			FROM (
				SELECT
					it.tag_id,
					it.image_id,
					i.thumbhash,
					ROW_NUMBER() OVER (PARTITION BY it.tag_id ORDER BY i.created_at DESC, i.id DESC) AS rn
				FROM image_tags it
				JOIN images i ON i.id = it.image_id
				WHERE it.tag_id = ANY($1)
					AND it.source <> '`+TagSourceManualRemoved+`'
			) s
			WHERE rn <= 4
			ORDER BY tag_id ASC, rn ASC
		`, tagIDs)
		if err != nil {
			return nil, fmt.Errorf("query tag samples: %w", err)
		}
		for sampleRows.Next() {
			var (
				tagID     int64
				imageID   uuid.UUID
				thumbHash *string
			)
			if err := sampleRows.Scan(&tagID, &imageID, &thumbHash); err != nil {
				sampleRows.Close()
				return nil, fmt.Errorf("scan tag sample: %w", err)
			}
			if idx, ok := idxByTagID[tagID]; ok {
				items[idx].SampleImageIDs = append(items[idx].SampleImageIDs, imageID)
				items[idx].SampleImages = append(items[idx].SampleImages, TagSampleImage{
					ID:        imageID,
					ThumbHash: thumbHash,
				})
			}
		}
		if err := sampleRows.Err(); err != nil {
			sampleRows.Close()
			return nil, fmt.Errorf("iterate tag samples: %w", err)
		}
		sampleRows.Close()
	}

	return &TagListResult{
		Items:          items,
		TotalCount:     totalCount,
		CategoryCounts: categoryCounts,
		HasMore:        hasMore,
	}, nil
}

// UpdateTagCategory changes a tag's category and returns the updated tag record.
func (r *BunTagRepository) UpdateTagCategory(ctx context.Context, tagID int64, category string) (*Tag, error) {
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to update tag category")
	}
	if !IsValidTagCategory(category) {
		return nil, fmt.Errorf("invalid tag category %q", category)
	}

	var tag Tag
	err := r.pool.QueryRow(ctx, `
		UPDATE tags
		SET category = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, name, category, created_at, updated_at
	`, tagID, category).Scan(
		&tag.ID,
		&tag.Name,
		&tag.Category,
		&tag.CreatedAt,
		&tag.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("update tag category: %w", err)
	}
	return &tag, nil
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
