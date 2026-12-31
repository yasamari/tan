package db

import (
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const (
	LibrarySortNewest          = "newest"
	LibrarySortOldest          = "oldest"
	LibrarySortPostedNewest    = "posted_newest"
	LibrarySortPostedOldest    = "posted_oldest"
	LibrarySortFavoritedNewest = "favorited_newest"
	LibrarySortLargest         = "largest"
	LibrarySortFilename        = "filename"
	LibrarySortShuffle         = "shuffle"

	LibraryTaggedAll      = "all"
	LibraryTaggedOnly     = "tagged"
	LibraryTaggedUntagged = "untagged"

	LibraryGroupNone = "none"
	LibraryGroupPost = "post"

	TrashReasonFilterAll    = "all"
	TrashReasonFilterManual = "manual"
	TrashReasonFilterAuto   = "auto"

	TagSortCount  = "count"
	TagSortName   = "name"
	TagSortRecent = "recent"

	SafeModeRating = "rating:g"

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

// IsValidLibrarySort reports whether sort is a supported library sort mode.
func IsValidLibrarySort(sort string) bool {
	switch sort {
	case LibrarySortNewest,
		LibrarySortOldest,
		LibrarySortPostedNewest,
		LibrarySortPostedOldest,
		LibrarySortFavoritedNewest,
		LibrarySortLargest,
		LibrarySortFilename,
		LibrarySortShuffle:
		return true
	default:
		return false
	}
}

// IsValidLibraryTagged reports whether tagged is a supported library tagged filter mode.
func IsValidLibraryTagged(tagged string) bool {
	switch tagged {
	case LibraryTaggedAll, LibraryTaggedOnly, LibraryTaggedUntagged:
		return true
	default:
		return false
	}
}

// IsValidLibraryGroupBy reports whether groupBy is a supported library grouping mode.
func IsValidLibraryGroupBy(groupBy string) bool {
	switch groupBy {
	case LibraryGroupNone, LibraryGroupPost:
		return true
	default:
		return false
	}
}

// LibraryCursor represents a keyset pagination cursor for library image queries.
type LibraryCursor struct {
	ID                   uuid.UUID `json:"id"`
	CreatedAt            time.Time `json:"created_at"`
	EffectivePostedAt    time.Time `json:"effective_posted_at,omitempty"`
	EffectiveFavoritedAt time.Time `json:"effective_favorited_at,omitempty"`
	SizeBytes            int64     `json:"size_bytes"`
	OriginalFilename     string    `json:"original_filename"`
	ShuffleKey           string    `json:"shuffle_key,omitempty"`
}

// ShuffleKey computes the deterministic hex digest used to order images when sort=shuffle.
// It matches PostgreSQL's md5(seed || ':' || id::text).
func ShuffleKey(seed string, id uuid.UUID) string {
	sum := md5.Sum([]byte(seed + ":" + id.String()))
	return hex.EncodeToString(sum[:])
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

// TrashFilter describes cursor pagination and reason filtering parameters for listing trashed images.
type TrashFilter struct {
	Reason string
	Cursor *TrashCursor
	Limit  int
}

// TrashImageItem pairs a library image summary item with its deletion timestamp and reason.
type TrashImageItem struct {
	LibraryImageItem `bun:",extend"`
	DeletedAt        time.Time `bun:"deleted_at"`
	DeletedReason    *string   `bun:"deleted_reason"`
}

// TrashPage holds a page of trashed images, total trashed count, and next cursor.
type TrashPage struct {
	Items      []TrashImageItem
	TotalCount int64
	NextCursor *TrashCursor
}

// LibraryFilter describes search, tag filtering, sorting, grouping, and cursor pagination parameters.
type LibraryFilter struct {
	Tags          []string
	ExcludeTags   []string
	Query         string
	Tagged        string
	FavoritesOnly bool
	GroupBy       string
	SafeMode      bool
	Sort          string
	Seed          string
	Cursor        *LibraryCursor
	Limit         int
}

// LibraryImageItem represents a summary image item returned for library and similarity grids.
type LibraryImageItem struct {
	ID               uuid.UUID  `bun:"id"`
	OriginalFilename string     `bun:"original_filename"`
	MimeType         string     `bun:"mime_type"`
	SizeBytes        int64      `bun:"size_bytes"`
	Width            *int       `bun:"width"`
	Height           *int       `bun:"height"`
	ThumbHash        *string    `bun:"thumbhash"`
	PostedAt         *time.Time `bun:"posted_at"`
	FavoritedAt      *time.Time `bun:"favorited_at"`
	CreatedAt        time.Time  `bun:"created_at"`
	HasThumbnail     bool       `bun:"has_thumbnail"`
	HasPreview       bool       `bun:"has_preview"`
	ThumbnailWidth   *int       `bun:"thumbnail_width"`
	ThumbnailHeight  *int       `bun:"thumbnail_height"`
	TagCount         int        `bun:"tag_count"`
	Rating           *string    `bun:"rating"`
	PostID           *uuid.UUID `bun:"post_id"`
	PostSite         *string    `bun:"post_site"`
	PageIndex        *int       `bun:"page_index"`
	PostImageCount   int        `bun:"post_image_count"`
}

// LibraryPage holds a page of library images plus its next cursor.
type LibraryPage struct {
	Items      []LibraryImageItem
	NextCursor *LibraryCursor
}

// ImageDetailRecord bundles an active image row and its generated variants.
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
	SafeMode       bool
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
	var pageQ *bun.SelectQuery
	hasNarrowFilters := len(filter.Tags) > 0 || len(filter.ExcludeTags) > 0 ||
		strings.TrimSpace(filter.Query) != "" || taggedMode != LibraryTaggedAll ||
		filter.SafeMode || filter.FavoritesOnly || sortMode == LibrarySortFavoritedNewest

	if filter.GroupBy == LibraryGroupPost && !hasNarrowFilters {
		// Fast path: scan images in index/cursor order and skip non-cover pages via index-assisted NOT EXISTS.
		pageQ = applyLibrarySummarySelect(conn.NewSelect().Model((*Image)(nil))).
			Where("i.deleted_at IS NULL").
			Where(`NOT EXISTS (
				SELECT 1
				FROM image_posts AS ip_self
				JOIN image_posts AS ip_other ON ip_other.post_id = ip_self.post_id
				JOIN images AS i_other ON i_other.id = ip_other.image_id AND i_other.deleted_at IS NULL
				WHERE ip_self.image_id = i.id
					AND (ip_other.page_index, ip_other.image_id) < (ip_self.page_index, ip_self.image_id)
			)`)
	} else if filter.GroupBy == LibraryGroupPost {
		// Filtered stack path: narrow by filters first, then keep one representative page per primary post.
		windowOrderExpr := `
				ORDER BY
					COALESCE((SELECT ip.page_index FROM image_posts AS ip WHERE ip.image_id = i.id ORDER BY ip.created_at ASC, ip.post_id ASC LIMIT 1), 0) ASC,
					i.id ASC`
		if sortMode == LibrarySortFavoritedNewest {
			windowOrderExpr = `
				ORDER BY
					i.favorited_at DESC NULLS LAST,
					COALESCE((SELECT ip.page_index FROM image_posts AS ip WHERE ip.image_id = i.id ORDER BY ip.created_at ASC, ip.post_id ASC LIMIT 1), 0) ASC,
					i.id ASC`
		}
		filteredQ := conn.NewSelect().
			Model((*Image)(nil)).
			Column("i.id").
			ColumnExpr(`ROW_NUMBER() OVER (
				PARTITION BY COALESCE(
					(SELECT ip.post_id FROM image_posts AS ip WHERE ip.image_id = i.id ORDER BY ip.created_at ASC, ip.post_id ASC LIMIT 1),
					i.id
				)` + windowOrderExpr + `
			) AS rn`).
			Where("i.deleted_at IS NULL")
		filteredQ = applyLibraryWhereClauses(filteredQ, filter.Tags, filter.ExcludeTags, filter.Query, taggedMode, filter.SafeMode, filter.FavoritesOnly)

		pageQ = applyLibrarySummarySelect(
			conn.NewSelect().
				With("grouped", filteredQ).
				Model((*Image)(nil)).
				Join("INNER JOIN grouped AS g ON g.id = i.id AND g.rn = 1"),
		)
	} else {
		pageQ = applyLibrarySummarySelect(conn.NewSelect().Model((*Image)(nil)))
		pageQ = pageQ.Where("i.deleted_at IS NULL")
		pageQ = applyLibraryWhereClauses(pageQ, filter.Tags, filter.ExcludeTags, filter.Query, taggedMode, filter.SafeMode, filter.FavoritesOnly)
	}
	if filter.Cursor != nil && filter.Cursor.ID != uuid.Nil {
		pageQ = applyLibraryCursor(pageQ, sortMode, filter.Seed, filter.FavoritesOnly, filter.Cursor)
	}
	pageQ = applyLibraryOrder(pageQ, sortMode, filter.Seed, filter.FavoritesOnly).Limit(int64(limit + 1))

	items := make([]LibraryImageItem, 0, min(limit, 32))
	if err := pageQ.Scan(ctx, &items); err != nil {
		return nil, fmt.Errorf("query library images: %w", err)
	}

	var nextCursor *LibraryCursor
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		effectivePostedAt := last.CreatedAt.UTC()
		if last.PostedAt != nil {
			effectivePostedAt = last.PostedAt.UTC()
		}
		effectiveFavoritedAt := time.Unix(0, 0).UTC()
		if last.FavoritedAt != nil {
			effectiveFavoritedAt = last.FavoritedAt.UTC()
		}
		var shuffleKey string
		if sortMode == LibrarySortShuffle {
			shuffleKey = ShuffleKey(filter.Seed, last.ID)
		}
		nextCursor = &LibraryCursor{
			ID:                   last.ID,
			CreatedAt:            last.CreatedAt.UTC(),
			EffectivePostedAt:    effectivePostedAt,
			EffectiveFavoritedAt: effectiveFavoritedAt,
			SizeBytes:            last.SizeBytes,
			OriginalFilename:     last.OriginalFilename,
			ShuffleKey:           shuffleKey,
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
	countQ := conn.NewSelect().
		Model((*Image)(nil)).
		Where("deleted_at IS NOT NULL")
	countQ = applyTrashReasonFilter(countQ, "", filter.Reason)
	totalCount, err := countQ.Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("count trashed images: %w", err)
	}

	pageQ := applyLibrarySummarySelect(conn.NewSelect().Model((*Image)(nil))).
		ColumnExpr("i.deleted_at").
		ColumnExpr("i.deleted_reason").
		Where("i.deleted_at IS NOT NULL")
	pageQ = applyTrashReasonFilter(pageQ, "i.", filter.Reason)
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

// ListLibraryItemsByIDs fetches summary library rows for the specified active image IDs in one query.
func (r *BunImageRepository) ListLibraryItemsByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]LibraryImageItem, error) {
	result := make(map[uuid.UUID]LibraryImageItem, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var items []LibraryImageItem
	if err := applyLibrarySummarySelect(r.conn(ctx).NewSelect().Model((*Image)(nil))).
		Where("i.id IN (?) AND i.deleted_at IS NULL", bun.In(ids)).
		Scan(ctx, &items); err != nil {
		return nil, fmt.Errorf("list library items by ids: %w", err)
	}
	for _, item := range items {
		result[item.ID] = item
	}
	return result, nil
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

// TrashImage marks an active image as manually deleted by setting deleted_at = NOW().
func (r *BunImageRepository) TrashImage(ctx context.Context, id uuid.UUID) error {
	return r.TrashImageWithReason(ctx, id, DeletedReasonManual)
}

// TrashImageWithReason marks an active image as deleted with the specified deletion reason.
func (r *BunImageRepository) TrashImageWithReason(ctx context.Context, id uuid.UUID, reason string) error {
	if reason == "" {
		reason = DeletedReasonManual
	}
	res, err := r.conn(ctx).NewUpdate().
		Model((*Image)(nil)).
		Set("deleted_at = NOW()").
		Set("deleted_reason = ?", reason).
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

// RestoreImage clears deleted_at on a trashed image and records validation_override when restoring auto-rejected items.
func (r *BunImageRepository) RestoreImage(ctx context.Context, id uuid.UUID) error {
	_, err := r.RestoreImageWithReason(ctx, id)
	return err
}

// RestoreImageWithReason restores a trashed image and returns its previous deleted_reason.
// When the image was auto-rejected by validation, validation_override is set to TRUE to prevent re-rejection loops.
func (r *BunImageRepository) RestoreImageWithReason(ctx context.Context, id uuid.UUID) (string, error) {
	var prevReason string
	err := r.conn(ctx).NewRaw(`
		WITH prev AS (
			SELECT id, COALESCE(deleted_reason, '') AS reason
			FROM images
			WHERE id = ? AND deleted_at IS NOT NULL
			FOR UPDATE
		)
		UPDATE images AS i
		SET deleted_at = NULL,
		    deleted_reason = NULL,
		    validation_override = CASE
		        WHEN prev.reason IN (?, ?) THEN TRUE
		        ELSE i.validation_override
		    END
		FROM prev
		WHERE i.id = prev.id
		RETURNING prev.reason
	`, id, DeletedReasonValidationReal, DeletedReasonValidationNotPainting).Scan(ctx, &prevReason)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("restore image: %w", err)
	}
	return prevReason, nil
}

const trashPurgeBatchSize = 1000

// DeleteTrashedImage permanently removes a trashed image row (cascading image_posts, variants, tags,
// suppressions, and embeddings), deletes any newly orphaned posts, and records all blob paths in deleted_blobs.
func (r *BunImageRepository) DeleteTrashedImage(ctx context.Context, id uuid.UUID) ([]string, error) {
	var paths []string
	err := runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
		var storagePath string
		if err := tx.NewSelect().
			Model((*Image)(nil)).
			Column("storage_path").
			Where("id = ? AND deleted_at IS NOT NULL", id).
			For("UPDATE").
			Limit(1).
			Scan(ctx, &storagePath); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("lock trashed image: %w", err)
		}

		var postIDs []uuid.UUID
		if err := tx.NewSelect().
			Model((*ImagePostLink)(nil)).
			Column("post_id").
			Where("image_id = ?", id).
			Scan(ctx, &postIDs); err != nil {
			return fmt.Errorf("list trashed image post links: %w", err)
		}

		var variantPaths []string
		if err := tx.NewSelect().
			Model((*ImageVariant)(nil)).
			Column("storage_path").
			Where("image_id = ?", id).
			Scan(ctx, &variantPaths); err != nil {
			return fmt.Errorf("list trashed image variants: %w", err)
		}

		res, err := tx.NewDelete().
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

		if len(postIDs) > 0 {
			if err := deleteOrphanedPostsTx(ctx, tx, postIDs); err != nil {
				return err
			}
		}

		paths = make([]string, 0, 1+len(variantPaths))
		paths = append(paths, storagePath)
		paths = append(paths, variantPaths...)
		return enqueueDeletedBlobsTx(ctx, tx, paths)
	})
	if err != nil {
		return nil, err
	}
	return paths, nil
}

// EmptyTrash permanently removes all trashed images from PostgreSQL in bounded batches
// (avoiding PostgreSQL's 65,535 bind parameter limit), deletes orphaned posts, and records
// all blob paths in deleted_blobs within each batch transaction.
func (r *BunImageRepository) EmptyTrash(ctx context.Context) (int64, []string, error) {
	return r.purgeTrashBatches(ctx, nil, false)
}

// PurgeExpiredTrash permanently removes trashed images whose deleted_at is older than cutoff
// (optionally restricted to auto-rejected validation reasons) in bounded batches.
func (r *BunImageRepository) PurgeExpiredTrash(ctx context.Context, cutoff time.Time, onlyAutoRejected bool) (int64, []string, error) {
	c := cutoff.UTC()
	return r.purgeTrashBatches(ctx, &c, onlyAutoRejected)
}

func (r *BunImageRepository) purgeTrashBatches(ctx context.Context, cutoff *time.Time, onlyAutoRejected bool) (int64, []string, error) {
	var totalDeleted int64
	var allPaths []string

	for {
		if err := ctx.Err(); err != nil {
			return totalDeleted, allPaths, err
		}

		var batchDeleted int64
		var batchPaths []string
		err := runInTx(ctx, r.db, nil, func(ctx context.Context, tx bun.IDB) error {
			var imageRows []struct {
				ID          uuid.UUID `bun:"id"`
				StoragePath string    `bun:"storage_path"`
			}
			sel := tx.NewSelect().
				Model((*Image)(nil)).
				Column("id", "storage_path").
				Where("deleted_at IS NOT NULL")
			if cutoff != nil {
				sel = sel.Where("deleted_at < ?", *cutoff)
			}
			if onlyAutoRejected {
				sel = sel.Where("deleted_reason IN (?, ?)", DeletedReasonValidationReal, DeletedReasonValidationNotPainting)
			}
			if err := sel.
				OrderExpr("deleted_at ASC, id ASC").
				Limit(trashPurgeBatchSize).
				For("UPDATE SKIP LOCKED").
				Scan(ctx, &imageRows); err != nil {
				return fmt.Errorf("select trashed images batch: %w", err)
			}
			if len(imageRows) == 0 {
				return nil
			}

			ids := make([]uuid.UUID, 0, len(imageRows))
			batchPaths = make([]string, 0, len(imageRows)*3)
			for _, row := range imageRows {
				ids = append(ids, row.ID)
				batchPaths = append(batchPaths, row.StoragePath)
			}

			var postIDs []uuid.UUID
			if err := tx.NewSelect().
				Model((*ImagePostLink)(nil)).
				ColumnExpr("DISTINCT post_id").
				Where("image_id IN (?)", bun.In(ids)).
				Scan(ctx, &postIDs); err != nil {
				return fmt.Errorf("select trashed image post links batch: %w", err)
			}

			var variantPaths []string
			if err := tx.NewSelect().
				Model((*ImageVariant)(nil)).
				Column("storage_path").
				Where("image_id IN (?)", bun.In(ids)).
				Scan(ctx, &variantPaths); err != nil {
				return fmt.Errorf("select trashed image variants batch: %w", err)
			}
			batchPaths = append(batchPaths, variantPaths...)

			res, err := tx.NewDelete().
				Model((*Image)(nil)).
				Where("id IN (?) AND deleted_at IS NOT NULL", bun.In(ids)).
				Exec(ctx)
			if err != nil {
				return fmt.Errorf("delete trashed images batch: %w", err)
			}
			rows, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("read emptied trash batch rows: %w", err)
			}
			batchDeleted = rows

			if len(postIDs) > 0 {
				if err := deleteOrphanedPostsTx(ctx, tx, postIDs); err != nil {
					return err
				}
			}

			return enqueueDeletedBlobsTx(ctx, tx, batchPaths)
		})
		if err != nil {
			return totalDeleted, allPaths, err
		}
		if batchDeleted == 0 {
			break
		}
		totalDeleted += batchDeleted
		allPaths = append(allPaths, batchPaths...)
		if batchDeleted < trashPurgeBatchSize {
			break
		}
	}

	return totalDeleted, allPaths, nil
}

// ListDeletedBlobs returns pending storage paths from the deleted_blobs outbox,
// skipping any path currently referenced by an existing image or variant as defense-in-depth.
func (r *BunImageRepository) ListDeletedBlobs(ctx context.Context, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 500
	}
	var paths []string
	if err := r.conn(ctx).NewSelect().
		Model((*DeletedBlob)(nil)).
		Column("dbq.storage_path").
		Where("NOT EXISTS (SELECT 1 FROM images AS i WHERE i.storage_path = dbq.storage_path)").
		Where("NOT EXISTS (SELECT 1 FROM image_variants AS iv WHERE iv.storage_path = dbq.storage_path)").
		OrderExpr("dbq.created_at ASC, dbq.storage_path ASC").
		Limit(int64(limit)).
		Scan(ctx, &paths); err != nil {
		return nil, fmt.Errorf("list deleted blobs: %w", err)
	}
	return paths, nil
}

// AckDeletedBlobs removes confirmed deleted storage paths from the deleted_blobs outbox.
func (r *BunImageRepository) AckDeletedBlobs(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	const chunkSize = 1000
	for start := 0; start < len(paths); start += chunkSize {
		end := min(start+chunkSize, len(paths))
		if _, err := r.conn(ctx).NewDelete().
			Model((*DeletedBlob)(nil)).
			Where("storage_path IN (?)", bun.In(paths[start:end])).
			Exec(ctx); err != nil {
			return fmt.Errorf("ack deleted blobs: %w", err)
		}
	}
	return nil
}

func deleteOrphanedPostsTx(ctx context.Context, tx bun.IDB, postIDs []uuid.UUID) error {
	if len(postIDs) == 0 {
		return nil
	}
	if _, err := tx.NewDelete().
		Model((*Post)(nil)).
		Where("p.id IN (?)", bun.In(postIDs)).
		Where("NOT EXISTS (SELECT 1 FROM image_posts AS ip WHERE ip.post_id = p.id)").
		Exec(ctx); err != nil {
		return fmt.Errorf("delete orphaned posts: %w", err)
	}
	return nil
}

func enqueueDeletedBlobsTx(ctx context.Context, tx bun.IDB, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	now := time.Now().UTC()
	seen := make(map[string]struct{}, len(paths))
	rows := make([]DeletedBlob, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		rows = append(rows, DeletedBlob{
			StoragePath: p,
			CreatedAt:   now,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	if _, err := tx.NewInsert().
		Model(&rows).
		On("CONFLICT (storage_path) DO NOTHING").
		Exec(ctx); err != nil {
		return fmt.Errorf("enqueue deleted blobs: %w", err)
	}
	return nil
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
func (r *BunImageRepository) ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int, safeMode bool) ([]SimilarImageItem, bool, error) {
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
		Where("ie.image_id <> ? AND i.deleted_at IS NULL", imageID)
	if safeMode {
		q = applySafeModeWhere(q)
	}
	q = q.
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
		ColumnExpr("i.posted_at").
		ColumnExpr("i.favorited_at").
		ColumnExpr("i.created_at").
		ColumnExpr("(vt.id IS NOT NULL) AS has_thumbnail").
		ColumnExpr("(vp.id IS NOT NULL) AS has_preview").
		ColumnExpr("vt.width AS thumbnail_width").
		ColumnExpr("vt.height AS thumbnail_height").
		ColumnExpr("COALESCE(tc.tag_count, 0) AS tag_count").
		ColumnExpr("rt.rating_name AS rating").
		ColumnExpr("pm.post_id").
		ColumnExpr("pm.post_site").
		ColumnExpr("pm.page_index").
		ColumnExpr("COALESCE(pm.post_image_count, 1) AS post_image_count").
		Join("LEFT JOIN image_variants AS vt ON vt.image_id = i.id AND vt.kind = ?", VariantKindThumbnail).
		Join("LEFT JOIN image_variants AS vp ON vp.image_id = i.id AND vp.kind = ?", VariantKindPreview).
		Join(`LEFT JOIN LATERAL (
			SELECT
				ip.post_id,
				p.site AS post_site,
				ip.page_index,
				(
					SELECT COUNT(*)::int
					FROM image_posts AS ip2
					JOIN images AS i2 ON i2.id = ip2.image_id AND i2.deleted_at IS NULL
					WHERE ip2.post_id = ip.post_id
				) AS post_image_count
			FROM image_posts AS ip
			JOIN posts AS p ON p.id = ip.post_id
			WHERE ip.image_id = i.id
			ORDER BY ip.created_at ASC, ip.post_id ASC
			LIMIT 1
		) pm ON TRUE`).
		Join(`LEFT JOIN LATERAL (
			SELECT COUNT(*)::int AS tag_count
			FROM image_tags AS it
			WHERE it.image_id = i.id
		) tc ON TRUE`).
		Join(`LEFT JOIN LATERAL (
			SELECT t.name AS rating_name
			FROM image_tags AS it
			JOIN tags AS t ON t.id = it.tag_id
			WHERE it.image_id = i.id
				AND t.category = ?
			ORDER BY (it.source = ?) DESC, it.confidence DESC NULLS LAST, t.name ASC
			LIMIT 1
		) rt ON TRUE`, TagCategoryRating, TagSourceManualAdded)
}

func applySafeModeWhere(q *bun.SelectQuery) *bun.SelectQuery {
	return q.Where(`(
		SELECT t_r.name
		FROM image_tags AS it_r
		JOIN tags AS t_r ON t_r.id = it_r.tag_id
		WHERE it_r.image_id = i.id
			AND t_r.category = ?
		ORDER BY (it_r.source = ?) DESC, it_r.confidence DESC NULLS LAST, t_r.name ASC
		LIMIT 1
	) = ?`, TagCategoryRating, TagSourceManualAdded, SafeModeRating)
}

func applyLibraryWhereClauses(q *bun.SelectQuery, tags, excludeTags []string, query, tagged string, safeMode, favoritesOnly bool) *bun.SelectQuery {
	if favoritesOnly {
		q = q.Where("i.favorited_at IS NOT NULL")
	}
	for _, rawTag := range tags {
		norm := NormalizeTagName(rawTag)
		if norm == "" {
			continue
		}
		q = q.Where(`EXISTS (
			SELECT 1
			FROM image_tags AS it
			JOIN tags AS t ON t.id = it.tag_id
			WHERE it.image_id = i.id
				AND t.name = ?
		)`, norm)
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
			FROM image_tags AS it
			JOIN tags AS t ON t.id = it.tag_id
			WHERE it.image_id = i.id
				AND t.name IN (?)
		)`, bun.In(normExcludes))
	}

	if trimmed := strings.TrimSpace(query); trimmed != "" {
		filePattern := "%" + EscapeLikePattern(trimmed) + "%"
		tagQuery := strings.ToLower(strings.Join(strings.Fields(trimmed), "_"))
		tagPattern := "%" + EscapeLikePattern(tagQuery) + "%"
		q = q.Where(`(
			i.original_filename ILIKE ? ESCAPE '\'
			OR EXISTS (
				SELECT 1
				FROM image_tags AS it
				JOIN tags AS t ON t.id = it.tag_id
				WHERE it.image_id = i.id
					AND (
						t.name &@ ?
						OR t.name LIKE ? ESCAPE '\'
						OR EXISTS (
							SELECT 1 FROM tag_translations AS tt
							WHERE tt.tag_name = t.name AND tt.label &@ ?
						)
						OR EXISTS (
							SELECT 1 FROM tag_search_aliases AS tsa
							WHERE tsa.tag_name = t.name AND tsa.terms &@ ?
						)
					)
			)
			OR EXISTS (
				SELECT 1
				FROM image_posts AS ip
				JOIN posts AS p ON p.id = ip.post_id
				LEFT JOIN authors AS a ON a.id = p.author_id
				WHERE ip.image_id = i.id
					AND (
						p.title &@ ?
						OR p.caption &@ ?
						OR a.name &@ ?
						OR a.handle &@ ?
					)
			)
		)`, filePattern, trimmed, tagPattern, trimmed, trimmed, trimmed, trimmed, trimmed, trimmed)
	}

	switch tagged {
	case LibraryTaggedOnly:
		q = q.Where(`EXISTS (
			SELECT 1
			FROM image_tags AS it
			WHERE it.image_id = i.id
		)`)
	case LibraryTaggedUntagged:
		q = q.Where(`NOT EXISTS (
			SELECT 1
			FROM image_tags AS it
			WHERE it.image_id = i.id
		)`)
	}

	if safeMode {
		q = applySafeModeWhere(q)
	}

	return q
}

func applyLibraryCursor(q *bun.SelectQuery, sortMode, seed string, favoritesOnly bool, cursor *LibraryCursor) *bun.SelectQuery {
	effectivePostedAt := cursor.EffectivePostedAt
	if effectivePostedAt.IsZero() {
		effectivePostedAt = cursor.CreatedAt
	}
	effectiveFavoritedAt := cursor.EffectiveFavoritedAt
	if effectiveFavoritedAt.IsZero() {
		effectiveFavoritedAt = time.Unix(0, 0).UTC()
	}
	switch sortMode {
	case LibrarySortOldest:
		return q.Where("(i.created_at, i.id) > (?, ?)", cursor.CreatedAt, cursor.ID)
	case LibrarySortPostedNewest:
		return q.Where("(COALESCE(i.posted_at, i.created_at), i.id) < (?, ?)", effectivePostedAt, cursor.ID)
	case LibrarySortPostedOldest:
		return q.Where("(COALESCE(i.posted_at, i.created_at), i.id) > (?, ?)", effectivePostedAt, cursor.ID)
	case LibrarySortFavoritedNewest:
		if favoritesOnly {
			return q.Where("(i.favorited_at, i.id) < (?, ?)", effectiveFavoritedAt, cursor.ID)
		}
		return q.Where("(COALESCE(i.favorited_at, TIMESTAMP WITH TIME ZONE 'epoch'), i.id) < (?, ?)", effectiveFavoritedAt, cursor.ID)
	case LibrarySortLargest:
		return q.Where("(i.size_bytes, i.id) < (?, ?)", cursor.SizeBytes, cursor.ID)
	case LibrarySortFilename:
		return q.Where("(i.original_filename, i.id) > (?, ?)", cursor.OriginalFilename, cursor.ID)
	case LibrarySortShuffle:
		shuffleKey := cursor.ShuffleKey
		if shuffleKey == "" {
			shuffleKey = ShuffleKey(seed, cursor.ID)
		}
		return q.Where("(md5(? || ':' || i.id::text), i.id) > (?, ?)", seed, shuffleKey, cursor.ID)
	default:
		return q.Where("(i.created_at, i.id) < (?, ?)", cursor.CreatedAt, cursor.ID)
	}
}

func applyTrashReasonFilter(q *bun.SelectQuery, prefix, reason string) *bun.SelectQuery {
	switch reason {
	case TrashReasonFilterManual:
		return q.Where(prefix+"deleted_reason IS NULL OR "+prefix+"deleted_reason = ?", DeletedReasonManual)
	case TrashReasonFilterAuto:
		return q.Where(prefix+"deleted_reason IN (?, ?)", DeletedReasonValidationReal, DeletedReasonValidationNotPainting)
	default:
		return q
	}
}

func applyLibraryOrder(q *bun.SelectQuery, sortMode, seed string, favoritesOnly bool) *bun.SelectQuery {
	switch sortMode {
	case LibrarySortOldest:
		return q.OrderExpr("i.created_at ASC, i.id ASC")
	case LibrarySortPostedNewest:
		return q.OrderExpr("COALESCE(i.posted_at, i.created_at) DESC, i.id DESC")
	case LibrarySortPostedOldest:
		return q.OrderExpr("COALESCE(i.posted_at, i.created_at) ASC, i.id ASC")
	case LibrarySortFavoritedNewest:
		if favoritesOnly {
			return q.OrderExpr("i.favorited_at DESC, i.id DESC")
		}
		return q.OrderExpr("COALESCE(i.favorited_at, TIMESTAMP WITH TIME ZONE 'epoch') DESC, i.id DESC")
	case LibrarySortLargest:
		return q.OrderExpr("i.size_bytes DESC, i.id DESC")
	case LibrarySortFilename:
		return q.OrderExpr("i.original_filename ASC, i.id ASC")
	case LibrarySortShuffle:
		return q.OrderExpr("md5(? || ':' || i.id::text) ASC, i.id ASC", seed)
	default:
		return q.OrderExpr("i.created_at DESC, i.id DESC")
	}
}

func deduplicateUUIDs(ids []uuid.UUID) []uuid.UUID {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// SetImageFavorite marks or unmarks an active image as favorited, preserving an existing favorited_at timestamp on idempotent favorite calls.
func (r *BunImageRepository) SetImageFavorite(ctx context.Context, id uuid.UUID, favorite bool) (*time.Time, error) {
	if favorite {
		var favoritedAt time.Time
		err := r.conn(ctx).NewUpdate().
			Model((*Image)(nil)).
			Set("favorited_at = COALESCE(favorited_at, NOW())").
			Where("id = ? AND deleted_at IS NULL", id).
			Returning("favorited_at").
			Scan(ctx, &favoritedAt)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, fmt.Errorf("favorite image: %w", err)
		}
		utc := favoritedAt.UTC()
		return &utc, nil
	}

	res, err := r.conn(ctx).NewUpdate().
		Model((*Image)(nil)).
		Set("favorited_at = NULL").
		Where("id = ? AND deleted_at IS NULL", id).
		Exec(ctx)
	if err != nil {
		return nil, fmt.Errorf("unfavorite image: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("read unfavorited image rows: %w", err)
	}
	if rows == 0 {
		return nil, ErrNotFound
	}
	return nil, nil
}

// BatchSetImageFavorite marks or unmarks all matching active images as favorited and returns the affected count.
func (r *BunImageRepository) BatchSetImageFavorite(ctx context.Context, ids []uuid.UUID, favorite bool) (int64, error) {
	uniqueIDs := deduplicateUUIDs(ids)
	if len(uniqueIDs) == 0 {
		return 0, nil
	}
	upd := r.conn(ctx).NewUpdate().
		Model((*Image)(nil)).
		Where("id IN (?) AND deleted_at IS NULL", bun.In(uniqueIDs))
	if favorite {
		upd = upd.Set("favorited_at = COALESCE(favorited_at, NOW())")
	} else {
		upd = upd.Set("favorited_at = NULL")
	}
	res, err := upd.Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("batch update image favorite: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read batch favorite rows: %w", err)
	}
	return rows, nil
}

// CountFavoriteImages counts active favorited images (optionally restricted to Safe Mode general-rated items).
func (r *BunImageRepository) CountFavoriteImages(ctx context.Context, safeMode bool) (int64, error) {
	q := r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Where("i.deleted_at IS NULL AND i.favorited_at IS NOT NULL")
	if safeMode {
		q = applySafeModeWhere(q)
	}
	n, err := q.Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count favorite images: %w", err)
	}
	return int64(n), nil
}

// BatchTrashImages moves all matching active images to the trash with the specified deletion reason.
func (r *BunImageRepository) BatchTrashImages(ctx context.Context, ids []uuid.UUID, reason string) (int64, error) {
	uniqueIDs := deduplicateUUIDs(ids)
	if len(uniqueIDs) == 0 {
		return 0, nil
	}
	if reason == "" {
		reason = DeletedReasonManual
	}
	res, err := r.conn(ctx).NewUpdate().
		Model((*Image)(nil)).
		Set("deleted_at = NOW()").
		Set("deleted_reason = ?", reason).
		Where("id IN (?) AND deleted_at IS NULL", bun.In(uniqueIDs)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("batch trash images: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read batch trashed image rows: %w", err)
	}
	return rows, nil
}

// BatchRestoreImagesWithReasons restores matching trashed images and returns each restored image ID with its prior deleted_reason.
func (r *BunImageRepository) BatchRestoreImagesWithReasons(ctx context.Context, ids []uuid.UUID) ([]RestoredImageRecord, error) {
	uniqueIDs := deduplicateUUIDs(ids)
	if len(uniqueIDs) == 0 {
		return nil, nil
	}
	var records []RestoredImageRecord
	err := r.conn(ctx).NewRaw(`
		WITH prev AS (
			SELECT id, COALESCE(deleted_reason, '') AS reason
			FROM images
			WHERE id IN (?) AND deleted_at IS NOT NULL
			ORDER BY id ASC
			FOR UPDATE
		)
		UPDATE images AS i
		SET deleted_at = NULL,
		    deleted_reason = NULL,
		    validation_override = CASE
		        WHEN prev.reason IN (?, ?) THEN TRUE
		        ELSE i.validation_override
		    END
		FROM prev
		WHERE i.id = prev.id
		RETURNING i.id, prev.reason
	`, bun.In(uniqueIDs), DeletedReasonValidationReal, DeletedReasonValidationNotPainting).Scan(ctx, &records)
	if err != nil {
		return nil, fmt.Errorf("batch restore images: %w", err)
	}
	return records, nil
}

// BatchDeleteTrashedImages permanently removes matching trashed images, cleans up orphaned posts,
// and enqueues their original and variant blob paths into deleted_blobs.
func (r *BunImageRepository) BatchDeleteTrashedImages(ctx context.Context, ids []uuid.UUID) (int64, []string, error) {
	uniqueIDs := deduplicateUUIDs(ids)
	if len(uniqueIDs) == 0 {
		return 0, nil, nil
	}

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
			Where("id IN (?) AND deleted_at IS NOT NULL", bun.In(uniqueIDs)).
			OrderExpr("id ASC").
			For("UPDATE").
			Scan(ctx, &imageRows); err != nil {
			return fmt.Errorf("lock trashed images for batch delete: %w", err)
		}
		if len(imageRows) == 0 {
			return nil
		}

		lockedIDs := make([]uuid.UUID, 0, len(imageRows))
		paths = make([]string, 0, len(imageRows)*3)
		for _, row := range imageRows {
			lockedIDs = append(lockedIDs, row.ID)
			paths = append(paths, row.StoragePath)
		}

		var postIDs []uuid.UUID
		if err := tx.NewSelect().
			Model((*ImagePostLink)(nil)).
			ColumnExpr("DISTINCT post_id").
			Where("image_id IN (?)", bun.In(lockedIDs)).
			Scan(ctx, &postIDs); err != nil {
			return fmt.Errorf("list trashed image post links for batch delete: %w", err)
		}

		var variantPaths []string
		if err := tx.NewSelect().
			Model((*ImageVariant)(nil)).
			Column("storage_path").
			Where("image_id IN (?)", bun.In(lockedIDs)).
			Scan(ctx, &variantPaths); err != nil {
			return fmt.Errorf("list trashed image variants for batch delete: %w", err)
		}
		paths = append(paths, variantPaths...)

		res, err := tx.NewDelete().
			Model((*Image)(nil)).
			Where("id IN (?) AND deleted_at IS NOT NULL", bun.In(lockedIDs)).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("batch delete trashed images: %w", err)
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("read batch deleted trashed image rows: %w", err)
		}
		deletedCount = rows

		if len(postIDs) > 0 {
			if err := deleteOrphanedPostsTx(ctx, tx, postIDs); err != nil {
				return err
			}
		}

		return enqueueDeletedBlobsTx(ctx, tx, paths)
	})
	if err != nil {
		return 0, nil, err
	}
	return deletedCount, paths, nil
}

// PreviewLibraryFilter returns the total matching item count and sample preview images for a saved search filter.
func (r *BunImageRepository) PreviewLibraryFilter(ctx context.Context, filter LibraryFilter, sampleLimit int) (*SavedSearchPreview, error) {
	if sampleLimit < 0 {
		sampleLimit = 0
	}
	if sampleLimit > 12 {
		sampleLimit = 12
	}

	sortMode := filter.Sort
	if sortMode == "" {
		sortMode = LibrarySortNewest
	}
	seed := filter.Seed
	if sortMode == LibrarySortShuffle && seed == "" {
		seed = "saved-search-preview"
	}
	taggedMode := filter.Tagged
	if taggedMode == "" {
		taggedMode = LibraryTaggedAll
	}

	conn := r.conn(ctx)
	hasNarrowFilters := len(filter.Tags) > 0 || len(filter.ExcludeTags) > 0 ||
		strings.TrimSpace(filter.Query) != "" || taggedMode != LibraryTaggedAll ||
		filter.SafeMode || filter.FavoritesOnly || sortMode == LibrarySortFavoritedNewest

	buildScopedSelect := func() *bun.SelectQuery {
		if filter.GroupBy == LibraryGroupPost && !hasNarrowFilters {
			return conn.NewSelect().
				Model((*Image)(nil)).
				Where("i.deleted_at IS NULL").
				Where(`NOT EXISTS (
					SELECT 1
					FROM image_posts AS ip_self
					JOIN image_posts AS ip_other ON ip_other.post_id = ip_self.post_id
					JOIN images AS i_other ON i_other.id = ip_other.image_id AND i_other.deleted_at IS NULL
					WHERE ip_self.image_id = i.id
						AND (ip_other.page_index, ip_other.image_id) < (ip_self.page_index, ip_self.image_id)
				)`)
		}
		if filter.GroupBy == LibraryGroupPost {
			windowOrderExpr := `
					ORDER BY
						COALESCE((SELECT ip.page_index FROM image_posts AS ip WHERE ip.image_id = i.id ORDER BY ip.created_at ASC, ip.post_id ASC LIMIT 1), 0) ASC,
						i.id ASC`
			if sortMode == LibrarySortFavoritedNewest {
				windowOrderExpr = `
					ORDER BY
						i.favorited_at DESC NULLS LAST,
						COALESCE((SELECT ip.page_index FROM image_posts AS ip WHERE ip.image_id = i.id ORDER BY ip.created_at ASC, ip.post_id ASC LIMIT 1), 0) ASC,
						i.id ASC`
			}
			filteredQ := conn.NewSelect().
				Model((*Image)(nil)).
				Column("i.id").
				ColumnExpr(`ROW_NUMBER() OVER (
					PARTITION BY COALESCE(
						(SELECT ip.post_id FROM image_posts AS ip WHERE ip.image_id = i.id ORDER BY ip.created_at ASC, ip.post_id ASC LIMIT 1),
						i.id
					)` + windowOrderExpr + `
				) AS rn`).
				Where("i.deleted_at IS NULL")
			filteredQ = applyLibraryWhereClauses(filteredQ, filter.Tags, filter.ExcludeTags, filter.Query, taggedMode, filter.SafeMode, filter.FavoritesOnly)

			return conn.NewSelect().
				With("grouped", filteredQ).
				Model((*Image)(nil)).
				Join("INNER JOIN grouped AS g ON g.id = i.id AND g.rn = 1")
		}
		q := conn.NewSelect().Model((*Image)(nil)).Where("i.deleted_at IS NULL")
		return applyLibraryWhereClauses(q, filter.Tags, filter.ExcludeTags, filter.Query, taggedMode, filter.SafeMode, filter.FavoritesOnly)
	}

	count, err := buildScopedSelect().Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("count saved search matches: %w", err)
	}
	preview := &SavedSearchPreview{
		MatchCount:   int64(count),
		SampleImages: []SavedSearchSampleImage{},
	}
	if count == 0 || sampleLimit == 0 {
		return preview, nil
	}

	var rows []struct {
		ID        uuid.UUID `bun:"id"`
		ThumbHash *string   `bun:"thumbhash"`
		Rating    *string   `bun:"rating"`
	}
	sampleQ := buildScopedSelect().
		ColumnExpr("i.id").
		ColumnExpr("i.thumbhash").
		ColumnExpr("rt.rating_name AS rating").
		Join(`LEFT JOIN LATERAL (
			SELECT t.name AS rating_name
			FROM image_tags AS it
			JOIN tags AS t ON t.id = it.tag_id
			WHERE it.image_id = i.id
				AND t.category = ?
			ORDER BY (it.source = ?) DESC, it.confidence DESC NULLS LAST, t.name ASC
			LIMIT 1
		) rt ON TRUE`, TagCategoryRating, TagSourceManualAdded)
	sampleQ = applyLibraryOrder(sampleQ, sortMode, seed, filter.FavoritesOnly).Limit(int64(sampleLimit))

	if err := sampleQ.Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("query saved search sample images: %w", err)
	}
	preview.SampleImages = make([]SavedSearchSampleImage, 0, len(rows))
	for _, row := range rows {
		preview.SampleImages = append(preview.SampleImages, SavedSearchSampleImage{
			ID:        row.ID,
			ThumbHash: row.ThumbHash,
			Rating:    row.Rating,
		})
	}
	return preview, nil
}
