package db

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ImageRepository abstracts persistence operations for uploaded image records and variants.
type ImageRepository interface {
	CreateImage(ctx context.Context, img *Image) error
	GetImageByID(ctx context.Context, id uuid.UUID) (*Image, error)
	UpdateImageThumbHash(ctx context.Context, imageID uuid.UUID, thumbHash string) error
	UpsertImageVariant(ctx context.Context, variant *ImageVariant) error
	GetImageVariant(ctx context.Context, imageID uuid.UUID, kind string) (*ImageVariant, error)
	ListImageVariants(ctx context.Context, imageID uuid.UUID) ([]ImageVariant, error)
	ListImageIDsMissingVariants(ctx context.Context, requiredKinds []string, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
	ListAllImageIDs(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
	GetImageFilenamesByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
	ListLibraryImages(ctx context.Context, filter LibraryFilter) (*LibraryPage, error)
	ListTrashedImages(ctx context.Context, filter TrashFilter) (*TrashPage, error)
	GetImageDetail(ctx context.Context, id uuid.UUID) (*ImageDetailRecord, error)
	TrashImage(ctx context.Context, id uuid.UUID) error
	RestoreImage(ctx context.Context, id uuid.UUID) error
	DeleteTrashedImage(ctx context.Context, id uuid.UUID) error
	EmptyTrash(ctx context.Context) (int64, []string, error)
	DeleteImage(ctx context.Context, id uuid.UUID) error
	ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int) ([]SimilarImageItem, bool, error)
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
	_, err := r.conn(ctx).NewInsert().Model(img).Exec(ctx)
	return err
}

func (r *BunImageRepository) GetImageByID(ctx context.Context, id uuid.UUID) (*Image, error) {
	return scanOne[Image](ctx, r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Where("id = ?", id).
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
	_, err := r.conn(ctx).NewInsert().
		Model(variant).
		On("CONFLICT (image_id, kind) DO UPDATE").
		Set("storage_path = EXCLUDED.storage_path").
		Set("mime_type = EXCLUDED.mime_type").
		Set("size_bytes = EXCLUDED.size_bytes").
		Set("width = EXCLUDED.width").
		Set("height = EXCLUDED.height").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx)
	return err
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

func (r *BunImageRepository) ListImageIDsMissingVariants(ctx context.Context, requiredKinds []string, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if len(requiredKinds) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 500
	}

	var ids []uuid.UUID
	q := r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Column("i.id").
		Join("LEFT JOIN image_variants AS iv ON iv.image_id = i.id AND iv.kind IN (?)", bun.In(requiredKinds)).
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
