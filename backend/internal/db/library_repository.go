package db

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const (
	LibrarySortNewest   = "newest"
	LibrarySortOldest   = "oldest"
	LibrarySortLargest  = "largest"
	LibrarySortFilename = "filename"

	LibraryTaggedAll      = "all"
	LibraryTaggedOnly     = "tagged"
	LibraryTaggedUntagged = "untagged"

	TagSortCount  = "count"
	TagSortName   = "name"
	TagSortRecent = "recent"

	defaultLibraryLimit = 60
	maxLibraryLimit     = 120
	defaultSimilarLimit = 16
	maxSimilarLimit     = 48
)

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// EscapeLikePattern escapes LIKE/ILIKE wildcard characters using '\' as the escape character.
func EscapeLikePattern(raw string) string {
	return likeEscaper.Replace(raw)
}

// LibraryCursor represents a keyset pagination cursor for library image queries.
type LibraryCursor struct {
	ID               uuid.UUID `json:"id"`
	CreatedAt        time.Time `json:"created_at"`
	SizeBytes        int64     `json:"size_bytes"`
	OriginalFilename string    `json:"original_filename"`
}

// EncodeLibraryCursor serializes cursor into an opaque URL-safe string.
func EncodeLibraryCursor(c *LibraryCursor) (string, error) {
	if c == nil || c.ID == uuid.Nil {
		return "", nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("marshal library cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// DecodeLibraryCursor parses an opaque URL-safe library pagination cursor.
func DecodeLibraryCursor(raw string) (*LibraryCursor, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, fmt.Errorf("decode library cursor: %w", err)
	}
	var c LibraryCursor
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("unmarshal library cursor: %w", err)
	}
	if c.ID == uuid.Nil {
		return nil, errors.New("library cursor missing id")
	}
	return &c, nil
}

// TrashCursor represents a keyset pagination cursor for trashed image queries.
type TrashCursor struct {
	ID        uuid.UUID `json:"id"`
	DeletedAt time.Time `json:"deleted_at"`
}

// EncodeTrashCursor serializes cursor into an opaque URL-safe string.
func EncodeTrashCursor(c *TrashCursor) (string, error) {
	if c == nil || c.ID == uuid.Nil {
		return "", nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("marshal trash cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// DecodeTrashCursor parses an opaque URL-safe trash pagination cursor.
func DecodeTrashCursor(raw string) (*TrashCursor, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, fmt.Errorf("decode trash cursor: %w", err)
	}
	var c TrashCursor
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("unmarshal trash cursor: %w", err)
	}
	if c.ID == uuid.Nil {
		return nil, errors.New("trash cursor missing id")
	}
	return &c, nil
}

// TrashFilter describes cursor pagination parameters for listing trashed images.
type TrashFilter struct {
	Cursor *TrashCursor
	Limit  int
}

// TrashImageItem pairs a library image summary item with its deletion timestamp.
type TrashImageItem struct {
	LibraryImageItem `bun:",extend"`
	DeletedAt        time.Time `bun:"deleted_at"`
}

// TrashPage holds a page of trashed images, total trashed count, and next cursor.
type TrashPage struct {
	Items      []TrashImageItem
	TotalCount int64
	NextCursor *TrashCursor
}

// LibraryFilter describes search, tag filtering, sorting, and cursor pagination parameters.
type LibraryFilter struct {
	Tags        []string
	ExcludeTags []string
	Query       string
	Tagged      string
	Sort        string
	Cursor      *LibraryCursor
	Limit       int
}

// LibraryImageItem represents a summary image item returned for library and similarity grids.
type LibraryImageItem struct {
	ID               uuid.UUID `bun:"id"`
	OriginalFilename string    `bun:"original_filename"`
	MimeType         string    `bun:"mime_type"`
	SizeBytes        int64     `bun:"size_bytes"`
	Width            *int      `bun:"width"`
	Height           *int      `bun:"height"`
	ThumbHash        *string   `bun:"thumbhash"`
	CreatedAt        time.Time `bun:"created_at"`
	HasThumbnail     bool      `bun:"has_thumbnail"`
	HasPreview       bool      `bun:"has_preview"`
	ThumbnailWidth   *int      `bun:"thumbnail_width"`
	ThumbnailHeight  *int      `bun:"thumbnail_height"`
	TagCount         int       `bun:"tag_count"`
	Rating           *string   `bun:"rating"`
}

// LibraryPage holds a page of library images plus its next cursor.
type LibraryPage struct {
	Items      []LibraryImageItem
	NextCursor *LibraryCursor
}

// ImageDetailRecord bundles an image and its generated variants.
type ImageDetailRecord struct {
	Image    Image
	Variants []ImageVariant
}

// SimilarImageItem pairs a library image item with its cosine similarity score.
type SimilarImageItem struct {
	LibraryImageItem `bun:",extend"`
	Similarity       float64 `bun:"similarity"`
}

// TagListFilter specifies filtering, sorting, and pagination options for listing tags.
type TagListFilter struct {
	Query          string
	Names          []string
	Category       string
	Sort           string
	OnlyUsed       bool
	IncludeSamples bool
	Limit          int
	Offset         int
}

// TagSampleImage identifies a sample image for a tag along with its optional ThumbHash placeholder.
type TagSampleImage struct {
	ID        uuid.UUID
	ThumbHash *string
}

// TagWithStats summarizes a tag together with active image count and optional sample image IDs.
type TagWithStats struct {
	ID             int64     `bun:"id"`
	Name           string    `bun:"name"`
	Category       string    `bun:"category"`
	ImageCount     int64     `bun:"image_count"`
	Translations   map[string]string
	SampleImageIDs []uuid.UUID
	SampleImages   []TagSampleImage
	CreatedAt      time.Time `bun:"created_at"`
	UpdatedAt      time.Time `bun:"updated_at"`
}

// TagListResult holds paginated tag results and per-category counts for the current base filter.
type TagListResult struct {
	Items          []TagWithStats
	TotalCount     int64
	CategoryCounts map[string]int64
	HasMore        bool
}

// ListLibraryImages returns keyset-paginated images filtered by tags, exclusions, free-text query,
// and tagging status.
func (r *BunImageRepository) ListLibraryImages(ctx context.Context, filter LibraryFilter) (*LibraryPage, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = defaultLibraryLimit
	}
	if limit > maxLibraryLimit {
		limit = maxLibraryLimit
	}

	sortMode := filter.Sort
	if sortMode == "" {
		sortMode = LibrarySortNewest
	}
	taggedMode := filter.Tagged
	if taggedMode == "" {
		taggedMode = LibraryTaggedAll
	}

	conn := r.conn(ctx)
	pageQ := applyLibrarySummarySelect(conn.NewSelect().Model((*Image)(nil)))
	pageQ = pageQ.Where("i.deleted_at IS NULL")
	pageQ = applyLibraryWhereClauses(pageQ, filter.Tags, filter.ExcludeTags, filter.Query, taggedMode)
	if filter.Cursor != nil && filter.Cursor.ID != uuid.Nil {
		pageQ = applyLibraryCursor(pageQ, sortMode, filter.Cursor)
	}
	pageQ = pageQ.OrderExpr(libraryOrderBySQL(sortMode)).Limit(int64(limit + 1))

	items := make([]LibraryImageItem, 0, min(limit, 32))
	if err := pageQ.Scan(ctx, &items); err != nil {
		return nil, fmt.Errorf("query library images: %w", err)
	}

	var nextCursor *LibraryCursor
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		nextCursor = &LibraryCursor{
			ID:               last.ID,
			CreatedAt:        last.CreatedAt.UTC(),
			SizeBytes:        last.SizeBytes,
			OriginalFilename: last.OriginalFilename,
		}
	}

	return &LibraryPage{
		Items:      items,
		NextCursor: nextCursor,
	}, nil
}

// ListTrashedImages returns keyset-paginated soft-deleted images ordered by most recently deleted.
func (r *BunImageRepository) ListTrashedImages(ctx context.Context, filter TrashFilter) (*TrashPage, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = defaultLibraryLimit
	}
	if limit > maxLibraryLimit {
		limit = maxLibraryLimit
	}

	conn := r.conn(ctx)
	totalCount, err := conn.NewSelect().
		Model((*Image)(nil)).
		Where("deleted_at IS NOT NULL").
		Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("count trashed images: %w", err)
	}

	pageQ := applyLibrarySummarySelect(conn.NewSelect().Model((*Image)(nil))).
		ColumnExpr("i.deleted_at").
		Where("i.deleted_at IS NOT NULL")
	if filter.Cursor != nil && filter.Cursor.ID != uuid.Nil {
		pageQ = pageQ.Where("(i.deleted_at, i.id) < (?, ?)", filter.Cursor.DeletedAt, filter.Cursor.ID)
	}
	pageQ = pageQ.OrderExpr("i.deleted_at DESC, i.id DESC").Limit(int64(limit + 1))

	items := make([]TrashImageItem, 0, min(limit, 32))
	if err := pageQ.Scan(ctx, &items); err != nil {
		return nil, fmt.Errorf("query trashed images: %w", err)
	}

	var nextCursor *TrashCursor
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		nextCursor = &TrashCursor{
			ID:        last.ID,
			DeletedAt: last.DeletedAt.UTC(),
		}
	}

	return &TrashPage{
		Items:      items,
		TotalCount: int64(totalCount),
		NextCursor: nextCursor,
	}, nil
}

// GetImageDetail fetches image metadata and variants for an active (non-trashed) image.
func (r *BunImageRepository) GetImageDetail(ctx context.Context, id uuid.UUID) (*ImageDetailRecord, error) {
	img, err := r.GetImageByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if img.DeletedAt != nil {
		return nil, ErrNotFound
	}

	variants, err := r.ListImageVariants(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list image variants: %w", err)
	}

	return &ImageDetailRecord{
		Image:    *img,
		Variants: variants,
	}, nil
}

// TrashImage marks an active image as deleted by setting deleted_at = NOW().
func (r *BunImageRepository) TrashImage(ctx context.Context, id uuid.UUID) error {
	res, err := r.conn(ctx).NewUpdate().
		Model((*Image)(nil)).
		Set("deleted_at = NOW()").
		Where("id = ? AND deleted_at IS NULL", id).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("trash image: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read trashed image rows: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// RestoreImage clears deleted_at on a trashed image.
func (r *BunImageRepository) RestoreImage(ctx context.Context, id uuid.UUID) error {
	res, err := r.conn(ctx).NewUpdate().
		Model((*Image)(nil)).
		Set("deleted_at = NULL").
		Where("id = ? AND deleted_at IS NOT NULL", id).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("restore image: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read restored image rows: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteTrashedImage permanently removes a trashed image row (cascading variants, tags, and embeddings).
func (r *BunImageRepository) DeleteTrashedImage(ctx context.Context, id uuid.UUID) error {
	res, err := r.conn(ctx).NewDelete().
		Model((*Image)(nil)).
		Where("id = ? AND deleted_at IS NOT NULL", id).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("delete trashed image: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deleted trashed image rows: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// EmptyTrash permanently removes all trashed images from PostgreSQL and returns the deleted count
// along with all original and variant storage paths to clean up from blob storage.
func (r *BunImageRepository) EmptyTrash(ctx context.Context) (int64, []string, error) {
	var deletedCount int64
	var paths []string

	err := runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
		var imageRows []struct {
			ID          uuid.UUID `bun:"id"`
			StoragePath string    `bun:"storage_path"`
		}
		if err := tx.NewSelect().
			Model((*Image)(nil)).
			Column("id", "storage_path").
			Where("deleted_at IS NOT NULL").
			Scan(ctx, &imageRows); err != nil {
			return fmt.Errorf("select trashed images: %w", err)
		}
		if len(imageRows) == 0 {
			return nil
		}

		ids := make([]uuid.UUID, 0, len(imageRows))
		paths = make([]string, 0, len(imageRows)*3)
		for _, row := range imageRows {
			ids = append(ids, row.ID)
			paths = append(paths, row.StoragePath)
		}

		var variantPaths []string
		if err := tx.NewSelect().
			Model((*ImageVariant)(nil)).
			Column("storage_path").
			Where("image_id IN (?)", bun.In(ids)).
			Scan(ctx, &variantPaths); err != nil {
			return fmt.Errorf("select trashed image variants: %w", err)
		}
		paths = append(paths, variantPaths...)

		res, err := tx.NewDelete().
			Model((*Image)(nil)).
			Where("id IN (?) AND deleted_at IS NOT NULL", bun.In(ids)).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("delete trashed images: %w", err)
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("read emptied trash rows: %w", err)
		}
		deletedCount = rows
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	return deletedCount, paths, nil
}

// DeleteImage removes the image row from PostgreSQL (cascading variants, tags, and embeddings).
func (r *BunImageRepository) DeleteImage(ctx context.Context, id uuid.UUID) error {
	res, err := r.conn(ctx).NewDelete().
		Model((*Image)(nil)).
		Where("id = ?", id).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("delete image: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deleted image rows: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// ListSimilarImages returns visually similar images ordered by cosine similarity using the VectorChord index.
func (r *BunImageRepository) ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int) ([]SimilarImageItem, bool, error) {
	if limit <= 0 {
		limit = defaultSimilarLimit
	}
	if limit > maxSimilarLimit {
		limit = maxSimilarLimit
	}

	conn := r.conn(ctx)
	var probe struct {
		ID        uuid.UUID `bun:"id"`
		Embedding *string   `bun:"embedding"`
	}
	err := conn.NewSelect().
		TableExpr("images AS i").
		ColumnExpr("i.id").
		ColumnExpr("ie.embedding::text AS embedding").
		Join("LEFT JOIN image_embeddings AS ie ON ie.image_id = i.id").
		Where("i.id = ? AND i.deleted_at IS NULL", imageID).
		Limit(1).
		Scan(ctx, &probe)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrNotFound
		}
		return nil, false, fmt.Errorf("load image embedding: %w", err)
	}
	if probe.Embedding == nil || *probe.Embedding == "" {
		return []SimilarImageItem{}, false, nil
	}
	embeddingLiteral := *probe.Embedding

	q := applyLibrarySummarySelect(
		conn.NewSelect().
			TableExpr("image_embeddings AS ie").
			Join("JOIN images AS i ON i.id = ie.image_id"),
	).
		ColumnExpr("GREATEST(0.0, LEAST(1.0, 1.0 - (ie.embedding <=> ?::vector)))::double precision AS similarity", embeddingLiteral).
		Where("ie.image_id <> ? AND i.deleted_at IS NULL", imageID).
		OrderExpr("ie.embedding <=> ?::vector ASC, i.id DESC", embeddingLiteral).
		Limit(int64(limit))

	items := make([]SimilarImageItem, 0, limit)
	if err := q.Scan(ctx, &items); err != nil {
		return nil, false, fmt.Errorf("query similar images: %w", err)
	}

	return items, true, nil
}

func applyLibrarySummarySelect(q *bun.SelectQuery) *bun.SelectQuery {
	return q.
		ColumnExpr("i.id").
		ColumnExpr("i.original_filename").
		ColumnExpr("i.mime_type").
		ColumnExpr("i.size_bytes").
		ColumnExpr("i.width").
		ColumnExpr("i.height").
		ColumnExpr("i.thumbhash").
		ColumnExpr("i.created_at").
		ColumnExpr("(vt.id IS NOT NULL) AS has_thumbnail").
		ColumnExpr("(vp.id IS NOT NULL) AS has_preview").
		ColumnExpr("vt.width AS thumbnail_width").
		ColumnExpr("vt.height AS thumbnail_height").
		ColumnExpr("COALESCE(tc.tag_count, 0) AS tag_count").
		ColumnExpr("rt.rating_name AS rating").
		Join("LEFT JOIN image_variants AS vt ON vt.image_id = i.id AND vt.kind = ?", VariantKindThumbnail).
		Join("LEFT JOIN image_variants AS vp ON vp.image_id = i.id AND vp.kind = ?", VariantKindPreview).
		Join(`LEFT JOIN LATERAL (
			SELECT COUNT(*)::int AS tag_count
			FROM image_tags it
			WHERE it.image_id = i.id AND it.source <> ?
		) tc ON TRUE`, TagSourceManualRemoved).
		Join(`LEFT JOIN LATERAL (
			SELECT t.name AS rating_name
			FROM image_tags it
			JOIN tags t ON t.id = it.tag_id
			WHERE it.image_id = i.id
				AND it.source <> ?
				AND t.category = ?
			ORDER BY (it.source = ?) DESC, it.confidence DESC NULLS LAST, t.name ASC
			LIMIT 1
		) rt ON TRUE`, TagSourceManualRemoved, TagCategoryRating, TagSourceManualAdded)
}

func applyLibraryWhereClauses(q *bun.SelectQuery, tags, excludeTags []string, query, tagged string) *bun.SelectQuery {
	for _, rawTag := range tags {
		norm := NormalizeTagName(rawTag)
		if norm == "" {
			continue
		}
		q = q.Where(`EXISTS (
			SELECT 1
			FROM image_tags it
			JOIN tags t ON t.id = it.tag_id
			WHERE it.image_id = i.id
				AND it.source <> ?
				AND LOWER(t.name) = ?
		)`, TagSourceManualRemoved, norm)
	}

	var normExcludes []string
	for _, rawTag := range excludeTags {
		if norm := NormalizeTagName(rawTag); norm != "" {
			normExcludes = append(normExcludes, norm)
		}
	}
	if len(normExcludes) > 0 {
		q = q.Where(`NOT EXISTS (
			SELECT 1
			FROM image_tags it
			JOIN tags t ON t.id = it.tag_id
			WHERE it.image_id = i.id
				AND it.source <> ?
				AND LOWER(t.name) IN (?)
		)`, TagSourceManualRemoved, bun.In(normExcludes))
	}

	if trimmed := strings.TrimSpace(query); trimmed != "" {
		filePattern := "%" + EscapeLikePattern(trimmed) + "%"
		tagQuery := strings.Join(strings.Fields(trimmed), "_")
		tagPattern := "%" + EscapeLikePattern(tagQuery) + "%"
		q = q.Where(`(
			i.original_filename ILIKE ? ESCAPE '\'
			OR EXISTS (
				SELECT 1
				FROM image_tags it
				JOIN tags t ON t.id = it.tag_id
				WHERE it.image_id = i.id
					AND it.source <> ?
					AND (
						t.name &@ ?
						OR t.name ILIKE ? ESCAPE '\'
						OR EXISTS (
							SELECT 1 FROM tag_translations tt
							WHERE tt.tag_name = LOWER(t.name) AND tt.label &@ ?
						)
						OR EXISTS (
							SELECT 1 FROM tag_search_aliases tsa
							WHERE tsa.tag_name = LOWER(t.name) AND tsa.terms &@ ?
						)
					)
			)
		)`, filePattern, TagSourceManualRemoved, trimmed, tagPattern, trimmed, trimmed)
	}

	switch tagged {
	case LibraryTaggedOnly:
		q = q.Where(`EXISTS (
			SELECT 1
			FROM image_tags it
			WHERE it.image_id = i.id AND it.source <> ?
		)`, TagSourceManualRemoved)
	case LibraryTaggedUntagged:
		q = q.Where(`NOT EXISTS (
			SELECT 1
			FROM image_tags it
			WHERE it.image_id = i.id AND it.source <> ?
		)`, TagSourceManualRemoved)
	}

	return q
}

func applyLibraryCursor(q *bun.SelectQuery, sortMode string, cursor *LibraryCursor) *bun.SelectQuery {
	switch sortMode {
	case LibrarySortOldest:
		return q.Where("(i.created_at, i.id) > (?, ?)", cursor.CreatedAt, cursor.ID)
	case LibrarySortLargest:
		return q.Where("(i.size_bytes, i.id) < (?, ?)", cursor.SizeBytes, cursor.ID)
	case LibrarySortFilename:
		return q.Where("(i.original_filename, i.id) > (?, ?)", cursor.OriginalFilename, cursor.ID)
	default:
		return q.Where("(i.created_at, i.id) < (?, ?)", cursor.CreatedAt, cursor.ID)
	}
}

func libraryOrderBySQL(sortMode string) string {
	switch sortMode {
	case LibrarySortOldest:
		return "i.created_at ASC, i.id ASC"
	case LibrarySortLargest:
		return "i.size_bytes DESC, i.id DESC"
	case LibrarySortFilename:
		return "i.original_filename ASC, i.id ASC"
	default:
		return "i.created_at DESC, i.id DESC"
	}
}
