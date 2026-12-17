package db

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
	ID               uuid.UUID
	UserID           uuid.UUID
	OriginalFilename string
	MimeType         string
	SizeBytes        int64
	Width            *int
	Height           *int
	ThumbHash        *string
	CreatedAt        time.Time
	HasThumbnail     bool
	HasPreview       bool
	ThumbnailWidth   *int
	ThumbnailHeight  *int
	TagCount         int
	Rating           *string
}

// LibraryPage holds a page of library images plus cursor and total match count.
type LibraryPage struct {
	Items      []LibraryImageItem
	NextCursor *LibraryCursor
	TotalCount int64
}

// ImageDetailRecord bundles an image, optional uploader username, and generated variants.
type ImageDetailRecord struct {
	Image            Image
	UploaderUsername *string
	Variants         []ImageVariant
}

// SimilarImageItem pairs a library image item with its cosine similarity score.
type SimilarImageItem struct {
	LibraryImageItem
	Similarity float64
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
	ID             int64
	Name           string
	Category       string
	ImageCount     int64
	SampleImageIDs []uuid.UUID
	SampleImages   []TagSampleImage
	CreatedAt      time.Time
	UpdatedAt      time.Time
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
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to list library images")
	}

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

	clauses, args := buildLibraryWhereClauses(filter.Tags, filter.ExcludeTags, filter.Query, taggedMode)

	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = " WHERE " + strings.Join(clauses, " AND ")
	}

	var totalCount int64
	countSQL := "SELECT COUNT(*) FROM images i" + whereSQL
	if err := r.pool.QueryRow(ctx, countSQL, args...).Scan(&totalCount); err != nil {
		return nil, fmt.Errorf("count library images: %w", err)
	}

	pageClauses := append([]string(nil), clauses...)
	pageArgs := append([]any(nil), args...)

	if filter.Cursor != nil && filter.Cursor.ID != uuid.Nil {
		var cursorClause string
		cursorClause, pageArgs = appendLibraryCursorClause(sortMode, filter.Cursor, pageArgs)
		if cursorClause != "" {
			pageClauses = append(pageClauses, cursorClause)
		}
	}

	pageWhereSQL := ""
	if len(pageClauses) > 0 {
		pageWhereSQL = " WHERE " + strings.Join(pageClauses, " AND ")
	}

	orderSQL := libraryOrderBySQL(sortMode)
	pageArgs = append(pageArgs, limit+1)
	limitPlaceholder := fmt.Sprintf("$%d", len(pageArgs))

	querySQL := `
		SELECT
			i.id,
			i.user_id,
			i.original_filename,
			i.mime_type,
			i.size_bytes,
			i.width,
			i.height,
			i.thumbhash,
			i.created_at,
			(vt.id IS NOT NULL) AS has_thumbnail,
			(vp.id IS NOT NULL) AS has_preview,
			vt.width AS thumbnail_width,
			vt.height AS thumbnail_height,
			COALESCE(tc.tag_count, 0) AS tag_count,
			rt.rating_name AS rating
		FROM images i
		LEFT JOIN image_variants vt ON vt.image_id = i.id AND vt.kind = '` + VariantKindThumbnail + `'
		LEFT JOIN image_variants vp ON vp.image_id = i.id AND vp.kind = '` + VariantKindPreview + `'
		LEFT JOIN LATERAL (
			SELECT COUNT(*)::int AS tag_count
			FROM image_tags it
			WHERE it.image_id = i.id AND it.source <> '` + TagSourceManualRemoved + `'
		) tc ON TRUE
		LEFT JOIN LATERAL (
			SELECT t.name AS rating_name
			FROM image_tags it
			JOIN tags t ON t.id = it.tag_id
			WHERE it.image_id = i.id
				AND it.source <> '` + TagSourceManualRemoved + `'
				AND t.category = '` + TagCategoryRating + `'
			ORDER BY (it.source = '` + TagSourceManualAdded + `') DESC, it.confidence DESC NULLS LAST, t.name ASC
			LIMIT 1
		) rt ON TRUE
	` + pageWhereSQL + ` ORDER BY ` + orderSQL + ` LIMIT ` + limitPlaceholder

	rows, err := r.pool.Query(ctx, querySQL, pageArgs...)
	if err != nil {
		return nil, fmt.Errorf("query library images: %w", err)
	}
	defer rows.Close()

	items := make([]LibraryImageItem, 0, min(limit, 32))
	for rows.Next() {
		item, err := scanLibraryImageItem(rows)
		if err != nil {
			return nil, fmt.Errorf("scan library image: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate library images: %w", err)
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
		TotalCount: totalCount,
	}, nil
}

// GetImageDetail fetches image metadata, optional uploader username, and variants.
func (r *BunImageRepository) GetImageDetail(ctx context.Context, id uuid.UUID) (*ImageDetailRecord, error) {
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to get image detail")
	}

	var (
		img      Image
		username *string
	)
	err := r.pool.QueryRow(ctx, `
		SELECT
			i.id,
			i.user_id,
			i.original_filename,
			i.storage_path,
			i.mime_type,
			i.size_bytes,
			i.sha256,
			i.width,
			i.height,
			i.thumbhash,
			i.created_at,
			u.username
		FROM images i
		LEFT JOIN users u ON u.id = i.user_id
		WHERE i.id = $1
	`, id).Scan(
		&img.ID,
		&img.UserID,
		&img.OriginalFilename,
		&img.StoragePath,
		&img.MimeType,
		&img.SizeBytes,
		&img.SHA256,
		&img.Width,
		&img.Height,
		&img.ThumbHash,
		&img.CreatedAt,
		&username,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("query image detail: %w", err)
	}

	variants, err := r.ListImageVariants(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list image variants: %w", err)
	}

	return &ImageDetailRecord{
		Image:            img,
		UploaderUsername: username,
		Variants:         variants,
	}, nil
}

// DeleteImage removes the image row from PostgreSQL (cascading variants, tags, and embeddings).
func (r *BunImageRepository) DeleteImage(ctx context.Context, id uuid.UUID) error {
	if r.pool == nil {
		return errors.New("pgx pool is required to delete image")
	}

	tag, err := r.pool.Exec(ctx, `DELETE FROM images WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete image: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListSimilarImages returns visually similar images ordered by cosine similarity using the VectorChord index.
func (r *BunImageRepository) ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int) ([]SimilarImageItem, bool, error) {
	if r.pool == nil {
		return nil, false, errors.New("pgx pool is required to list similar images")
	}
	if limit <= 0 {
		limit = defaultSimilarLimit
	}
	if limit > maxSimilarLimit {
		limit = maxSimilarLimit
	}

	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM images WHERE id = $1)`, imageID).Scan(&exists); err != nil {
		return nil, false, fmt.Errorf("check image existence: %w", err)
	}
	if !exists {
		return nil, false, ErrNotFound
	}

	var embeddingLiteral string
	err := r.pool.QueryRow(ctx, `SELECT embedding::text FROM image_embeddings WHERE image_id = $1`, imageID).Scan(&embeddingLiteral)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return []SimilarImageItem{}, false, nil
		}
		return nil, false, fmt.Errorf("load image embedding: %w", err)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT
			i.id,
			i.user_id,
			i.original_filename,
			i.mime_type,
			i.size_bytes,
			i.width,
			i.height,
			i.thumbhash,
			i.created_at,
			(vt.id IS NOT NULL) AS has_thumbnail,
			(vp.id IS NOT NULL) AS has_preview,
			vt.width AS thumbnail_width,
			vt.height AS thumbnail_height,
			COALESCE(tc.tag_count, 0) AS tag_count,
			rt.rating_name AS rating,
			GREATEST(0.0, LEAST(1.0, 1.0 - (ie.embedding <=> $2::vector)))::double precision AS similarity
		FROM image_embeddings ie
		JOIN images i ON i.id = ie.image_id
		LEFT JOIN image_variants vt ON vt.image_id = i.id AND vt.kind = '`+VariantKindThumbnail+`'
		LEFT JOIN image_variants vp ON vp.image_id = i.id AND vp.kind = '`+VariantKindPreview+`'
		LEFT JOIN LATERAL (
			SELECT COUNT(*)::int AS tag_count
			FROM image_tags it
			WHERE it.image_id = i.id AND it.source <> '`+TagSourceManualRemoved+`'
		) tc ON TRUE
		LEFT JOIN LATERAL (
			SELECT t.name AS rating_name
			FROM image_tags it
			JOIN tags t ON t.id = it.tag_id
			WHERE it.image_id = i.id
				AND it.source <> '`+TagSourceManualRemoved+`'
				AND t.category = '`+TagCategoryRating+`'
			ORDER BY (it.source = '`+TagSourceManualAdded+`') DESC, it.confidence DESC NULLS LAST, t.name ASC
			LIMIT 1
		) rt ON TRUE
		WHERE ie.image_id <> $1
		ORDER BY ie.embedding <=> $2::vector ASC, i.id DESC
		LIMIT $3
	`, imageID, embeddingLiteral, limit)
	if err != nil {
		return nil, false, fmt.Errorf("query similar images: %w", err)
	}
	defer rows.Close()

	items := make([]SimilarImageItem, 0, limit)
	for rows.Next() {
		var (
			item       LibraryImageItem
			similarity float64
		)
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&item.OriginalFilename,
			&item.MimeType,
			&item.SizeBytes,
			&item.Width,
			&item.Height,
			&item.ThumbHash,
			&item.CreatedAt,
			&item.HasThumbnail,
			&item.HasPreview,
			&item.ThumbnailWidth,
			&item.ThumbnailHeight,
			&item.TagCount,
			&item.Rating,
			&similarity,
		); err != nil {
			return nil, false, fmt.Errorf("scan similar image: %w", err)
		}
		items = append(items, SimilarImageItem{
			LibraryImageItem: item,
			Similarity:       similarity,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("iterate similar images: %w", err)
	}

	return items, true, nil
}

func buildLibraryWhereClauses(tags, excludeTags []string, query, tagged string) ([]string, []any) {
	var (
		clauses []string
		args    []any
	)

	for _, rawTag := range tags {
		norm := NormalizeTagName(rawTag)
		if norm == "" {
			continue
		}
		args = append(args, norm)
		clauses = append(clauses, fmt.Sprintf(`
			EXISTS (
				SELECT 1
				FROM image_tags it
				JOIN tags t ON t.id = it.tag_id
				WHERE it.image_id = i.id
					AND it.source <> '`+TagSourceManualRemoved+`'
					AND LOWER(t.name) = $%d
			)`, len(args)))
	}

	var normExcludes []string
	for _, rawTag := range excludeTags {
		if norm := NormalizeTagName(rawTag); norm != "" {
			normExcludes = append(normExcludes, norm)
		}
	}
	if len(normExcludes) > 0 {
		args = append(args, normExcludes)
		clauses = append(clauses, fmt.Sprintf(`
			NOT EXISTS (
				SELECT 1
				FROM image_tags it
				JOIN tags t ON t.id = it.tag_id
				WHERE it.image_id = i.id
					AND it.source <> '`+TagSourceManualRemoved+`'
					AND LOWER(t.name) = ANY($%d)
			)`, len(args)))
	}

	if q := strings.TrimSpace(query); q != "" {
		filePattern := "%" + EscapeLikePattern(q) + "%"
		tagQuery := strings.Join(strings.Fields(q), "_")
		tagPattern := "%" + EscapeLikePattern(tagQuery) + "%"
		args = append(args, filePattern, tagPattern)
		fileIdx := len(args) - 1
		tagIdx := len(args)
		clauses = append(clauses, fmt.Sprintf(`(
			i.original_filename ILIKE $%d ESCAPE '\'
			OR EXISTS (
				SELECT 1
				FROM image_tags it
				JOIN tags t ON t.id = it.tag_id
				WHERE it.image_id = i.id
					AND it.source <> '`+TagSourceManualRemoved+`'
					AND t.name ILIKE $%d ESCAPE '\'
			)
		)`, fileIdx, tagIdx))
	}

	switch tagged {
	case LibraryTaggedOnly:
		clauses = append(clauses, `
			EXISTS (
				SELECT 1
				FROM image_tags it
				WHERE it.image_id = i.id AND it.source <> '`+TagSourceManualRemoved+`'
			)`)
	case LibraryTaggedUntagged:
		clauses = append(clauses, `
			NOT EXISTS (
				SELECT 1
				FROM image_tags it
				WHERE it.image_id = i.id AND it.source <> '`+TagSourceManualRemoved+`'
			)`)
	}

	return clauses, args
}

func appendLibraryCursorClause(sortMode string, cursor *LibraryCursor, args []any) (string, []any) {
	switch sortMode {
	case LibrarySortOldest:
		args = append(args, cursor.CreatedAt, cursor.ID)
		return fmt.Sprintf(`(i.created_at, i.id) > ($%d, $%d)`, len(args)-1, len(args)), args
	case LibrarySortLargest:
		args = append(args, cursor.SizeBytes, cursor.ID)
		return fmt.Sprintf(`(i.size_bytes, i.id) < ($%d, $%d)`, len(args)-1, len(args)), args
	case LibrarySortFilename:
		args = append(args, cursor.OriginalFilename, cursor.ID)
		return fmt.Sprintf(`(i.original_filename, i.id) > ($%d, $%d)`, len(args)-1, len(args)), args
	default:
		args = append(args, cursor.CreatedAt, cursor.ID)
		return fmt.Sprintf(`(i.created_at, i.id) < ($%d, $%d)`, len(args)-1, len(args)), args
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

func scanLibraryImageItem(row pgx.Row) (LibraryImageItem, error) {
	var item LibraryImageItem
	err := row.Scan(
		&item.ID,
		&item.UserID,
		&item.OriginalFilename,
		&item.MimeType,
		&item.SizeBytes,
		&item.Width,
		&item.Height,
		&item.ThumbHash,
		&item.CreatedAt,
		&item.HasThumbnail,
		&item.HasPreview,
		&item.ThumbnailWidth,
		&item.ThumbnailHeight,
		&item.TagCount,
		&item.Rating,
	)
	return item, err
}
