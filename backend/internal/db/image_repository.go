package db

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ImageRepository abstracts persistence operations for uploaded image records and variants.
type ImageRepository interface {
	CreateImage(ctx context.Context, img *Image) error
	GetImageByID(ctx context.Context, id uuid.UUID) (*Image, error)
	ListImagesByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*Image, error)
	GetImageBySHA256(ctx context.Context, sha256 string) (*Image, error)
	GetImageByPostPage(ctx context.Context, postID uuid.UUID, pageIndex int) (*Image, error)
	UpdateImageThumbHash(ctx context.Context, imageID uuid.UUID, thumbHash string) error
	UpsertImageVariant(ctx context.Context, variant *ImageVariant) error
	GetImageVariant(ctx context.Context, imageID uuid.UUID, kind string) (*ImageVariant, error)
	ListImageVariants(ctx context.Context, imageID uuid.UUID) ([]ImageVariant, error)
	ListImageVariantsByImageIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]ImageVariant, error)
	ListImageIDsMissingVariants(ctx context.Context, requiredKinds []string, minSpecVersion int, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
	ListAllImageIDs(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
	GetImageFilenamesByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
	ListLibraryImages(ctx context.Context, filter LibraryFilter) (*LibraryPage, error)
	ListLibraryItemsByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]LibraryImageItem, error)
	ListTrashedImages(ctx context.Context, filter TrashFilter) (*TrashPage, error)
	GetImageDetail(ctx context.Context, id uuid.UUID) (*ImageDetailRecord, error)
	TrashImage(ctx context.Context, id uuid.UUID) error
	TrashImageWithReason(ctx context.Context, id uuid.UUID, reason string) error
	RestoreImage(ctx context.Context, id uuid.UUID) error
	RestoreImageWithReason(ctx context.Context, id uuid.UUID) (string, error)
	DeleteTrashedImage(ctx context.Context, id uuid.UUID) ([]string, error)
	EmptyTrash(ctx context.Context) (int64, []string, error)
	PurgeExpiredTrash(ctx context.Context, cutoff time.Time, onlyAutoRejected bool) (int64, []string, error)
	ListDeletedBlobs(ctx context.Context, limit int) ([]string, error)
	AckDeletedBlobs(ctx context.Context, paths []string) error
	DeleteImage(ctx context.Context, id uuid.UUID) error
	ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int, safeMode bool) ([]SimilarImageItem, bool, error)
	SetImageFavorite(ctx context.Context, id uuid.UUID, favorite bool) (*time.Time, error)
	BatchSetImageFavorite(ctx context.Context, ids []uuid.UUID, favorite bool) (int64, error)
	CountFavoriteImages(ctx context.Context, safeMode bool) (int64, error)
	BatchTrashImages(ctx context.Context, ids []uuid.UUID, reason string) (int64, error)
	BatchRestoreImagesWithReasons(ctx context.Context, ids []uuid.UUID) ([]RestoredImageRecord, error)
	BatchDeleteTrashedImages(ctx context.Context, ids []uuid.UUID) (int64, []string, error)
	PreviewLibraryFilter(ctx context.Context, filter LibraryFilter, sampleLimit int) (*SavedSearchPreview, error)
}

// BunImageRepository implements ImageRepository using Bun on PostgreSQL.
type BunImageRepository struct {
	db *bun.DB
}

var _ ImageRepository = (*BunImageRepository)(nil)

// NewImageRepository returns a Bun-backed ImageRepository.
func NewImageRepository(db *bun.DB) *BunImageRepository {
	return &BunImageRepository{db: db}
}

func (r *BunImageRepository) conn(ctx context.Context) bun.IDB {
	return connFromContext(ctx, r.db)
}

func (r *BunImageRepository) CreateImage(ctx context.Context, img *Image) error {
	conn := r.conn(ctx)
	if _, err := conn.NewInsert().Model(img).Exec(ctx); err != nil {
		return err
	}
	// Clear any pending outbox deletion for this content-addressed path in case an identical
	// SHA-256 image was permanently deleted earlier and its blob removal had not drained yet.
	if img.StoragePath != "" {
		if _, err := conn.NewDelete().
			Model((*DeletedBlob)(nil)).
			Where("storage_path = ?", img.StoragePath).
			Exec(ctx); err != nil {
			return fmt.Errorf("clear deleted_blobs for recreated original: %w", err)
		}
	}
	return nil
}

func (r *BunImageRepository) GetImageByID(ctx context.Context, id uuid.UUID) (*Image, error) {
	return scanOne[Image](ctx, r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Where("id = ?", id).
		Limit(1))
}

func (r *BunImageRepository) ListImagesByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*Image, error) {
	result := make(map[uuid.UUID]*Image, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var rows []Image
	if err := r.conn(ctx).NewSelect().
		Model(&rows).
		Where("id IN (?) AND deleted_at IS NULL", bun.In(ids)).
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list images by ids: %w", err)
	}
	for i := range rows {
		img := rows[i]
		result[img.ID] = &img
	}
	return result, nil
}

func (r *BunImageRepository) GetImageBySHA256(ctx context.Context, sha256 string) (*Image, error) {
	return scanOne[Image](ctx, r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Where("sha256 = ?", sha256).
		Limit(1))
}

func (r *BunImageRepository) GetImageByPostPage(ctx context.Context, postID uuid.UUID, pageIndex int) (*Image, error) {
	return scanOne[Image](ctx, r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Join("JOIN image_posts AS ip ON ip.image_id = i.id").
		Where("ip.post_id = ? AND ip.page_index = ?", postID, pageIndex).
		Limit(1))
}

func (r *BunImageRepository) UpdateImageThumbHash(ctx context.Context, imageID uuid.UUID, thumbHash string) error {
	res, err := r.conn(ctx).NewUpdate().
		Model((*Image)(nil)).
		Set("thumbhash = ?", thumbHash).
		Where("id = ?", imageID).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("update image thumbhash: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read updated image thumbhash rows: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *BunImageRepository) UpsertImageVariant(ctx context.Context, variant *ImageVariant) error {
	if variant.SpecVersion <= 0 {
		variant.SpecVersion = 1
	}
	conn := r.conn(ctx)
	if _, err := conn.NewInsert().
		Model(variant).
		On("CONFLICT (image_id, kind) DO UPDATE").
		Set("spec_version = EXCLUDED.spec_version").
		Set("storage_path = EXCLUDED.storage_path").
		Set("mime_type = EXCLUDED.mime_type").
		Set("size_bytes = EXCLUDED.size_bytes").
		Set("width = EXCLUDED.width").
		Set("height = EXCLUDED.height").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx); err != nil {
		return err
	}
	if variant.StoragePath != "" {
		if _, err := conn.NewDelete().
			Model((*DeletedBlob)(nil)).
			Where("storage_path = ?", variant.StoragePath).
			Exec(ctx); err != nil {
			return fmt.Errorf("clear deleted_blobs for recreated variant: %w", err)
		}
	}
	return nil
}

func (r *BunImageRepository) GetImageVariant(ctx context.Context, imageID uuid.UUID, kind string) (*ImageVariant, error) {
	return scanOne[ImageVariant](ctx, r.conn(ctx).NewSelect().
		Model((*ImageVariant)(nil)).
		Where("image_id = ? AND kind = ?", imageID, kind).
		Limit(1))
}

func (r *BunImageRepository) ListImageVariants(ctx context.Context, imageID uuid.UUID) ([]ImageVariant, error) {
	var variants []ImageVariant
	err := r.conn(ctx).NewSelect().
		Model(&variants).
		Where("image_id = ?", imageID).
		Order("kind ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return variants, nil
}

func (r *BunImageRepository) ListImageVariantsByImageIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]ImageVariant, error) {
	result := make(map[uuid.UUID][]ImageVariant, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var variants []ImageVariant
	if err := r.conn(ctx).NewSelect().
		Model(&variants).
		Where("image_id IN (?)", bun.In(ids)).
		OrderExpr("image_id ASC, kind ASC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list image variants by ids: %w", err)
	}
	for _, v := range variants {
		result[v.ImageID] = append(result[v.ImageID], v)
	}
	return result, nil
}

func (r *BunImageRepository) ListImageIDsMissingVariants(ctx context.Context, requiredKinds []string, minSpecVersion int, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if len(requiredKinds) == 0 {
		return nil, nil
	}
	if minSpecVersion <= 0 {
		minSpecVersion = 1
	}
	if limit <= 0 {
		limit = 500
	}

	var ids []uuid.UUID
	q := r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Column("i.id").
		Join("LEFT JOIN image_variants AS iv ON iv.image_id = i.id AND iv.kind IN (?) AND iv.spec_version >= ?", bun.In(requiredKinds), minSpecVersion).
		Where("i.deleted_at IS NULL").
		Group("i.id", "i.thumbhash").
		Having("COUNT(DISTINCT iv.kind) < ? OR i.thumbhash IS NULL OR i.thumbhash = ''", len(requiredKinds)).
		Order("i.id ASC").
		Limit(int64(limit))

	if afterID != nil && *afterID != uuid.Nil {
		q = q.Where("i.id > ?", *afterID)
	}

	if err := q.Scan(ctx, &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

func (r *BunImageRepository) ListAllImageIDs(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if limit <= 0 {
		limit = 500
	}

	var ids []uuid.UUID
	q := r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Column("id").
		Where("deleted_at IS NULL").
		Order("id ASC").
		Limit(int64(limit))

	if afterID != nil && *afterID != uuid.Nil {
		q = q.Where("id > ?", *afterID)
	}

	if err := q.Scan(ctx, &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

func (r *BunImageRepository) GetImageFilenamesByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	result := make(map[uuid.UUID]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}

	var rows []struct {
		ID               uuid.UUID `bun:"id"`
		OriginalFilename string    `bun:"original_filename"`
	}
	if err := r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Column("id", "original_filename").
		Where("id IN (?)", bun.In(ids)).
		Scan(ctx, &rows); err != nil {
		return nil, err
	}

	for _, row := range rows {
		result[row.ID] = row.OriginalFilename
	}
	return result, nil
}
