package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PredictedTagInput represents a tag produced by an automatic tagger, classifier, or metadata parser.
// When TagID > 0, the existing tag row with that ID is attached directly without name lookup.
type PredictedTagInput struct {
	TagID      int64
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
	SaveSourceTags(ctx context.Context, imageID uuid.UUID, source string, tags []PredictedTagInput) error
	AddSourceTags(ctx context.Context, imageID uuid.UUID, source string, tags []PredictedTagInput) error
	AddManualImageTag(ctx context.Context, imageID uuid.UUID, name, category string) error
	RemoveManualImageTagByID(ctx context.Context, imageID uuid.UUID, tagID int64) error
	BatchUpdateManualImageTags(ctx context.Context, imageIDs []uuid.UUID, addTags []BatchTagAddInput, removeTagNames []string) (int64, error)
	ListImageTags(ctx context.Context, imageID uuid.UUID) ([]ImageTagWithDetails, error)
	ListImageTagsByImageIDs(ctx context.Context, imageIDs []uuid.UUID) (map[uuid.UUID][]ImageTagWithDetails, error)
	HasImageEmbedding(ctx context.Context, imageID uuid.UUID) (bool, error)
	ListImageIDsWithEmbeddings(ctx context.Context, imageIDs []uuid.UUID) (map[uuid.UUID]bool, error)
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
		if t.TagID == 0 && !IsValidTagCategory(t.Category) {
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
			if err := attachTagsForSource(ctx, tx, params.ImageID, TagSourceAuto, deduped, true, now); err != nil {
				return err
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

// SaveSourceTags replaces tags for imageID originating from source ('classifier' or 'metadata')
// while preserving tags from all other sources and respecting image_tag_suppressions.
func (r *BunTagRepository) SaveSourceTags(ctx context.Context, imageID uuid.UUID, source string, tags []PredictedTagInput) error {
	return r.writeSourceTags(ctx, imageID, source, tags, true)
}

// AddSourceTags attaches tags for imageID originating from source ('classifier' or 'metadata')
// without removing existing tags from that source (used when linking an additional post to an already-ingested image).
func (r *BunTagRepository) AddSourceTags(ctx context.Context, imageID uuid.UUID, source string, tags []PredictedTagInput) error {
	return r.writeSourceTags(ctx, imageID, source, tags, false)
}

func (r *BunTagRepository) writeSourceTags(ctx context.Context, imageID uuid.UUID, source string, tags []PredictedTagInput, replaceExisting bool) error {
	if imageID == uuid.Nil {
		return errors.New("image id is required")
	}
	if source != TagSourceClassifier && source != TagSourceMetadata {
		return fmt.Errorf("unsupported automated tag source %q", source)
	}

	deduped := deduplicatePredictedTags(tags)
	for _, t := range deduped {
		if t.TagID == 0 && !IsValidTagCategory(t.Category) {
			return fmt.Errorf("invalid tag category %q for tag %q", t.Category, t.Name)
		}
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

		if replaceExisting {
			if _, err := tx.NewDelete().
				Model((*ImageTag)(nil)).
				Where("image_id = ? AND source = ?", imageID, source).
				Exec(ctx); err != nil {
				return fmt.Errorf("clear previous %s tags: %w", source, err)
			}
		}

		if len(deduped) == 0 {
			return nil
		}

		return attachTagsForSource(ctx, tx, imageID, source, deduped, false, time.Now().UTC())
	})
}

// attachTagsForSource resolves tags without updating existing tag rows (avoiding row-lock deadlocks
// and MVCC write amplification), skips any tags suppressed in image_tag_suppressions, and inserts image_tags rows.
func attachTagsForSource(
	ctx context.Context,
	tx bun.IDB,
	imageID uuid.UUID,
	source string,
	deduped []PredictedTagInput,
	alwaysSetConfidence bool,
	now time.Time,
) error {
	namedTags := make([]Tag, 0, len(deduped))
	names := make([]string, 0, len(deduped))
	for _, t := range deduped {
		if t.TagID > 0 {
			continue
		}
		namedTags = append(namedTags, Tag{
			Name:      t.Name,
			Category:  t.Category,
			CreatedAt: now,
			UpdatedAt: now,
		})
		names = append(names, t.Name)
	}

	tagIDByName := make(map[string]int64, len(namedTags))
	if len(namedTags) > 0 {
		if _, err := tx.NewInsert().
			Model(&namedTags).
			On("CONFLICT (name) DO NOTHING").
			Exec(ctx); err != nil {
			return fmt.Errorf("ensure %s tags: %w", source, err)
		}

		var resolved []struct {
			ID   int64  `bun:"id"`
			Name string `bun:"name"`
		}
		if err := tx.NewSelect().
			Model((*Tag)(nil)).
			Column("id", "name").
			Where("name IN (?)", bun.In(names)).
			Scan(ctx, &resolved); err != nil {
			return fmt.Errorf("resolve %s tag ids: %w", source, err)
		}
		for _, r := range resolved {
			tagIDByName[r.Name] = r.ID
		}
	}

	candidateIDs := make([]int64, 0, len(deduped))
	for _, t := range deduped {
		if t.TagID > 0 {
			candidateIDs = append(candidateIDs, t.TagID)
		} else if id, ok := tagIDByName[t.Name]; ok {
			candidateIDs = append(candidateIDs, id)
		}
	}

	suppressed := make(map[int64]struct{})
	if len(candidateIDs) > 0 {
		var suppressedIDs []int64
		if err := tx.NewSelect().
			Model((*ImageTagSuppression)(nil)).
			Column("tag_id").
			Where("image_id = ? AND tag_id IN (?)", imageID, bun.In(candidateIDs)).
			Scan(ctx, &suppressedIDs); err != nil {
			return fmt.Errorf("load tag suppressions: %w", err)
		}
		for _, sid := range suppressedIDs {
			suppressed[sid] = struct{}{}
		}
	}

	imageTags := make([]ImageTag, 0, len(deduped))
	seenTagIDs := make(map[int64]struct{}, len(deduped))
	for _, t := range deduped {
		tagID := t.TagID
		if tagID == 0 {
			id, ok := tagIDByName[t.Name]
			if !ok {
				return fmt.Errorf("missing tag id for %q after ensure", t.Name)
			}
			tagID = id
		}
		if _, isSuppressed := suppressed[tagID]; isSuppressed {
			continue
		}
		if _, dup := seenTagIDs[tagID]; dup {
			continue
		}
		seenTagIDs[tagID] = struct{}{}

		var conf *float32
		if alwaysSetConfidence || t.Confidence > 0 {
			c := t.Confidence
			conf = &c
		}
		imageTags = append(imageTags, ImageTag{
			ImageID:    imageID,
			TagID:      tagID,
			Source:     source,
			Confidence: conf,
			CreatedAt:  now,
			UpdatedAt:  now,
		})
	}

	if len(imageTags) == 0 {
		return nil
	}

	// ON CONFLICT DO NOTHING preserves manual_added and other existing source rows.
	if _, err := tx.NewInsert().
		Model(&imageTags).
		On("CONFLICT (image_id, tag_id) DO NOTHING").
		Exec(ctx); err != nil {
		return fmt.Errorf("insert %s image_tags: %w", source, err)
	}
	return nil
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

		if _, err := tx.NewDelete().
			Model((*ImageTagSuppression)(nil)).
			Where("image_id = ? AND tag_id = ?", imageID, tagID).
			Exec(ctx); err != nil {
			return fmt.Errorf("clear manual tag suppression: %w", err)
		}

		if err := upsertManualImageTag(ctx, tx, imageID, tagID, TagSourceManualAdded, now); err != nil {
			return fmt.Errorf("upsert manual_added image_tag: %w", err)
		}
		return nil
	})
}

// ListImageTags returns all active tags for an image.
func (r *BunTagRepository) ListImageTags(ctx context.Context, imageID uuid.UUID) ([]ImageTagWithDetails, error) {
	byImage, err := r.ListImageTagsByImageIDs(ctx, []uuid.UUID{imageID})
	if err != nil {
		return nil, err
	}
	return byImage[imageID], nil
}

// ListImageTagsByImageIDs returns active tags grouped by image ID, deduplicating tag translation lookups.
func (r *BunTagRepository) ListImageTagsByImageIDs(ctx context.Context, imageIDs []uuid.UUID) (map[uuid.UUID][]ImageTagWithDetails, error) {
	result := make(map[uuid.UUID][]ImageTagWithDetails, len(imageIDs))
	if len(imageIDs) == 0 {
		return result, nil
	}

	var rows []struct {
		ImageID    uuid.UUID `bun:"image_id"`
		TagID      int64     `bun:"tag_id"`
		Name       string    `bun:"name"`
		Category   string    `bun:"category"`
		Source     string    `bun:"source"`
		Confidence *float32  `bun:"confidence"`
		CreatedAt  time.Time `bun:"created_at"`
		UpdatedAt  time.Time `bun:"updated_at"`
	}
	if err := r.conn(ctx).NewSelect().
		TableExpr("image_tags AS it").
		ColumnExpr("it.image_id AS image_id").
		ColumnExpr("t.id AS tag_id").
		ColumnExpr("t.name AS name").
		ColumnExpr("t.category AS category").
		ColumnExpr("it.source AS source").
		ColumnExpr("it.confidence AS confidence").
		ColumnExpr("it.created_at AS created_at").
		ColumnExpr("it.updated_at AS updated_at").
		Join("JOIN tags AS t ON t.id = it.tag_id").
		Where("it.image_id IN (?)", bun.In(imageIDs)).
		OrderExpr("it.image_id ASC, t.category ASC, it.confidence DESC NULLS LAST, t.name ASC").
		Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("list image tags by ids: %w", err)
	}
	if len(rows) == 0 {
		return result, nil
	}

	uniqueNames := make([]string, 0, len(rows))
	seenNames := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if _, ok := seenNames[row.Name]; !ok {
			seenNames[row.Name] = struct{}{}
			uniqueNames = append(uniqueNames, row.Name)
		}
	}

	translationsByName := make(map[string]map[string]string, len(uniqueNames))
	var transRows []struct {
		TagName string `bun:"tag_name"`
		Lang    string `bun:"lang"`
		Label   string `bun:"label"`
	}
	if err := r.conn(ctx).NewSelect().
		TableExpr("tag_translations AS tt").
		ColumnExpr("tt.tag_name").
		ColumnExpr("tt.lang").
		ColumnExpr("tt.label").
		Where("tt.tag_name IN (?)", bun.In(uniqueNames)).
		Scan(ctx, &transRows); err != nil {
		return nil, fmt.Errorf("list tag translations: %w", err)
	}
	for _, tr := range transRows {
		m := translationsByName[tr.TagName]
		if m == nil {
			m = make(map[string]string)
			translationsByName[tr.TagName] = m
		}
		m[tr.Lang] = tr.Label
	}

	for _, row := range rows {
		var translations map[string]string
		if src := translationsByName[row.Name]; len(src) > 0 {
			translations = src
		}
		result[row.ImageID] = append(result[row.ImageID], ImageTagWithDetails{
			TagID:        row.TagID,
			Name:         row.Name,
			Category:     row.Category,
			Source:       row.Source,
			Confidence:   row.Confidence,
			Translations: translations,
			CreatedAt:    row.CreatedAt,
			UpdatedAt:    row.UpdatedAt,
		})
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

// ListImageIDsWithEmbeddings returns the subset of imageIDs that have a persisted embedding vector.
func (r *BunTagRepository) ListImageIDsWithEmbeddings(ctx context.Context, imageIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	result := make(map[uuid.UUID]bool, len(imageIDs))
	if len(imageIDs) == 0 {
		return result, nil
	}
	var found []uuid.UUID
	if err := r.conn(ctx).NewSelect().
		Model((*ImageEmbedding)(nil)).
		Column("image_id").
		Where("image_id IN (?)", bun.In(imageIDs)).
		Scan(ctx, &found); err != nil {
		return nil, fmt.Errorf("list image embeddings by ids: %w", err)
	}
	for _, id := range found {
		result[id] = true
	}
	return result, nil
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

// RemoveManualImageTagByID removes an image's active tag and records a suppression tombstone.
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

		if _, err := tx.NewDelete().
			Model((*ImageTag)(nil)).
			Where("image_id = ? AND tag_id = ?", imageID, tagID).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete active image_tag: %w", err)
		}

		if _, err := tx.NewInsert().
			Model(&ImageTagSuppression{
				ImageID:   imageID,
				TagID:     tagID,
				CreatedAt: time.Now().UTC(),
			}).
			On("CONFLICT (image_id, tag_id) DO NOTHING").
			Exec(ctx); err != nil {
			return fmt.Errorf("insert image_tag_suppression: %w", err)
		}
		return nil
	})
}

// BatchUpdateManualImageTags atomically attaches addTags (as manual_added, clearing suppressions)
// and removes/suppresses removeTagNames across all active images in imageIDs.
// It returns the number of active images matched.
func (r *BunTagRepository) BatchUpdateManualImageTags(
	ctx context.Context,
	imageIDs []uuid.UUID,
	addTags []BatchTagAddInput,
	removeTagNames []string,
) (int64, error) {
	uniqueImageIDs := deduplicateUUIDs(imageIDs)
	if len(uniqueImageIDs) == 0 {
		return 0, nil
	}

	addByName := make(map[string]string, len(addTags))
	for _, item := range addTags {
		norm := NormalizeTagName(item.Name)
		if norm == "" {
			return 0, errors.New("tag name must not be empty")
		}
		if item.Category != "" && !IsValidTagCategory(item.Category) {
			return 0, fmt.Errorf("invalid tag category %q", item.Category)
		}
		if existingCat, exists := addByName[norm]; !exists || item.Category != "" {
			if item.Category != "" {
				addByName[norm] = item.Category
			} else {
				addByName[norm] = existingCat
			}
		}
	}

	removeSet := make(map[string]struct{}, len(removeTagNames))
	for _, raw := range removeTagNames {
		norm := NormalizeTagName(raw)
		if norm == "" {
			return 0, errors.New("tag name must not be empty")
		}
		if _, conflict := addByName[norm]; conflict {
			return 0, fmt.Errorf("cannot add and remove the same tag %q in one batch", norm)
		}
		removeSet[norm] = struct{}{}
	}

	sortedAddNames := make([]string, 0, len(addByName))
	for name := range addByName {
		sortedAddNames = append(sortedAddNames, name)
	}
	sort.Strings(sortedAddNames)

	sortedRemoveNames := make([]string, 0, len(removeSet))
	for name := range removeSet {
		sortedRemoveNames = append(sortedRemoveNames, name)
	}
	sort.Strings(sortedRemoveNames)

	var matchedCount int64
	err := runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
		var activeIDs []uuid.UUID
		if err := tx.NewSelect().
			Model((*Image)(nil)).
			Column("id").
			Where("id IN (?) AND deleted_at IS NULL", bun.In(uniqueImageIDs)).
			OrderExpr("id ASC").
			Scan(ctx, &activeIDs); err != nil {
			return fmt.Errorf("select active images for batch tag edit: %w", err)
		}
		matchedCount = int64(len(activeIDs))
		if len(activeIDs) == 0 || (len(sortedAddNames) == 0 && len(sortedRemoveNames) == 0) {
			return nil
		}

		now := time.Now().UTC()

		if len(sortedAddNames) > 0 {
			addTagIDs := make([]int64, 0, len(sortedAddNames))
			for _, name := range sortedAddNames {
				cat := addByName[name]
				tag := &Tag{
					Name:      name,
					Category:  cat,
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
				if cat != "" {
					q = q.Set("category = EXCLUDED.category")
				}
				var tagID int64
				if err := q.Returning("id").Scan(ctx, &tagID); err != nil {
					return fmt.Errorf("upsert batch manual tag %q: %w", name, err)
				}
				addTagIDs = append(addTagIDs, tagID)
			}

			if _, err := tx.NewDelete().
				Model((*ImageTagSuppression)(nil)).
				Where("image_id IN (?) AND tag_id IN (?)", bun.In(activeIDs), bun.In(addTagIDs)).
				Exec(ctx); err != nil {
				return fmt.Errorf("clear batch tag suppressions: %w", err)
			}

			rows := make([]ImageTag, 0, len(activeIDs)*len(addTagIDs))
			for _, imgID := range activeIDs {
				for _, tagID := range addTagIDs {
					rows = append(rows, ImageTag{
						ImageID:    imgID,
						TagID:      tagID,
						Source:     TagSourceManualAdded,
						Confidence: nil,
						CreatedAt:  now,
						UpdatedAt:  now,
					})
				}
			}
			const insertChunk = 2000
			for start := 0; start < len(rows); start += insertChunk {
				chunk := rows[start:min(start+insertChunk, len(rows))]
				if _, err := tx.NewInsert().
					Model(&chunk).
					On("CONFLICT (image_id, tag_id) DO UPDATE").
					Set("source = EXCLUDED.source").
					Set("confidence = NULL").
					Set("updated_at = EXCLUDED.updated_at").
					Exec(ctx); err != nil {
					return fmt.Errorf("upsert batch manual_added image_tags: %w", err)
				}
			}
		}

		if len(sortedRemoveNames) > 0 {
			ensureTags := make([]Tag, 0, len(sortedRemoveNames))
			for _, name := range sortedRemoveNames {
				ensureTags = append(ensureTags, Tag{
					Name:      name,
					Category:  TagCategoryGeneral,
					CreatedAt: now,
					UpdatedAt: now,
				})
			}
			if _, err := tx.NewInsert().
				Model(&ensureTags).
				On("CONFLICT (name) DO NOTHING").
				Exec(ctx); err != nil {
				return fmt.Errorf("ensure batch removed tags: %w", err)
			}

			var removeTagIDs []int64
			if err := tx.NewSelect().
				Model((*Tag)(nil)).
				Column("id").
				Where("name IN (?)", bun.In(sortedRemoveNames)).
				OrderExpr("id ASC").
				Scan(ctx, &removeTagIDs); err != nil {
				return fmt.Errorf("resolve batch removed tag ids: %w", err)
			}

			if len(removeTagIDs) > 0 {
				if _, err := tx.NewDelete().
					Model((*ImageTag)(nil)).
					Where("image_id IN (?) AND tag_id IN (?)", bun.In(activeIDs), bun.In(removeTagIDs)).
					Exec(ctx); err != nil {
					return fmt.Errorf("delete batch image_tags: %w", err)
				}

				supRows := make([]ImageTagSuppression, 0, len(activeIDs)*len(removeTagIDs))
				for _, imgID := range activeIDs {
					for _, tagID := range removeTagIDs {
						supRows = append(supRows, ImageTagSuppression{
							ImageID:   imgID,
							TagID:     tagID,
							CreatedAt: now,
						})
					}
				}
				const supChunk = 2000
				for start := 0; start < len(supRows); start += supChunk {
					chunk := supRows[start:min(start+supChunk, len(supRows))]
					if _, err := tx.NewInsert().
						Model(&chunk).
						On("CONFLICT (image_id, tag_id) DO NOTHING").
						Exec(ctx); err != nil {
						return fmt.Errorf("insert batch image_tag_suppressions: %w", err)
					}
				}
			}
		}

		return nil
	})
	if err != nil {
		return 0, err
	}
	return matchedCount, nil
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
  LEFT JOIN image_tags AS it ON it.tag_id = t.id
  LEFT JOIN images AS i ON i.id = it.image_id AND i.deleted_at IS NULL
  GROUP BY t.id
),
base AS MATERIALIZED (
  SELECT * FROM tag_stats
  WHERE TRUE`)
	if filter.OnlyUsed {
		sql.WriteString(` AND image_count > 0`)
	}
	if qNorm != "" {
		sql.WriteString(` AND (
			name &@ ?
			OR name LIKE ? ESCAPE '\'
			OR REPLACE(name, '_', ' ') LIKE ? ESCAPE '\'
			OR EXISTS (
				SELECT 1 FROM tag_translations AS tt
				WHERE tt.tag_name = tag_stats.name AND tt.label &@ ?
			)
			OR EXISTS (
				SELECT 1 FROM tag_search_aliases AS tsa
				WHERE tsa.tag_name = tag_stats.name AND tsa.terms &@ ?
			)
		)`)
		args = append(args, qTrimmed, normPattern, rawPattern, qTrimmed, qTrimmed)
	}
	if len(normNames) > 0 {
		sql.WriteString(` AND name IN (?)`)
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

	orderSQL := "name ASC, id ASC"
	if sortMode == TagSortRecent {
		orderSQL = "updated_at DESC, id DESC"
	} else if sortMode != TagSortName {
		if qNorm != "" {
			prefixNorm := EscapeLikePattern(qNorm) + "%"
			prefixRaw := EscapeLikePattern(qLower) + "%"
			orderSQL = `(name = ?) DESC, (name LIKE ? ESCAPE '\' OR REPLACE(name, '_', ' ') LIKE ? ESCAPE '\') DESC, image_count DESC, name ASC, id ASC`
			args = append(args, qNorm, prefixNorm, prefixRaw)
		} else {
			orderSQL = "image_count DESC, name ASC, id ASC"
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
          WHERE tt.tag_name = o.name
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
            WHERE it.tag_id = o.id AND i.deleted_at IS NULL`)
		if filter.SafeMode {
			sql.WriteString(`
              AND (
                SELECT t_r.name
                FROM image_tags AS it_r
                JOIN tags AS t_r ON t_r.id = it_r.tag_id
                WHERE it_r.image_id = i.id
                  AND t_r.category = ?
                ORDER BY (it_r.source = ?) DESC, it_r.confidence DESC NULLS LAST, t_r.name ASC
                LIMIT 1
              ) = ?`)
			args = append(args, TagCategoryRating, TagSourceManualAdded, SafeModeRating)
		}
		sql.WriteString(`
            ORDER BY i.created_at DESC, i.id DESC
            LIMIT 4
          ) AS s
        ), '[]'::jsonb)`)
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
	seenName := make(map[string]int, len(tags))
	seenID := make(map[int64]int, len(tags))
	out := make([]PredictedTagInput, 0, len(tags))
	for _, t := range tags {
		if t.TagID > 0 {
			if idx, ok := seenID[t.TagID]; ok {
				if t.Confidence > out[idx].Confidence {
					out[idx] = t
				}
				continue
			}
			seenID[t.TagID] = len(out)
			out = append(out, t)
			continue
		}
		name := NormalizeTagName(t.Name)
		if name == "" {
			continue
		}
		t.Name = name
		if idx, ok := seenName[name]; ok {
			if t.Confidence > out[idx].Confidence {
				out[idx] = t
			}
			continue
		}
		seenName[name] = len(out)
		out = append(out, t)
	}
	// Deterministic ascending order prevents lock-order inversion across concurrent inserts.
	sort.Slice(out, func(i, j int) bool {
		if out[i].TagID != out[j].TagID {
			return out[i].TagID < out[j].TagID
		}
		return out[i].Name < out[j].Name
	})
	return out
}
