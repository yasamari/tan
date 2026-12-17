package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/uptrace/bun"
)

// ImageRepository abstracts persistence operations for uploaded image records and variants.
type ImageRepository interface {
	CreateImage(ctx context.Context, img *Image) error
	CreateImageWithTx(ctx context.Context, img *Image, afterInsert func(ctx context.Context, tx pgx.Tx) error) error
	GetImageByID(ctx context.Context, id uuid.UUID) (*Image, error)
	UpdateImageThumbHash(ctx context.Context, imageID uuid.UUID, thumbHash string) error
	UpsertImageVariant(ctx context.Context, variant *ImageVariant) error
	GetImageVariant(ctx context.Context, imageID uuid.UUID, kind string) (*ImageVariant, error)
	ListImageVariants(ctx context.Context, imageID uuid.UUID) ([]ImageVariant, error)
	ListImageIDsMissingVariants(ctx context.Context, requiredKinds []string, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
	ListAllImageIDs(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
	GetImageFilenamesByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
	ListLibraryImages(ctx context.Context, filter LibraryFilter) (*LibraryPage, error)
	GetImageDetail(ctx context.Context, id uuid.UUID) (*ImageDetailRecord, error)
	DeleteImage(ctx context.Context, id uuid.UUID) error
	ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int) ([]SimilarImageItem, bool, error)
}

// BunImageRepository implements ImageRepository using Bun and pgxpool on PostgreSQL.
type BunImageRepository struct {
	db   *bun.DB
	pool *pgxpool.Pool
}

// NewImageRepository returns a PostgreSQL-backed ImageRepository.
func NewImageRepository(db *bun.DB, pool *pgxpool.Pool) *BunImageRepository {
	return &BunImageRepository{db: db, pool: pool}
}

func (r *BunImageRepository) CreateImage(ctx context.Context, img *Image) error {
	_, err := r.db.NewInsert().Model(img).Exec(ctx)
	return err
}

// CreateImageWithTx inserts the image row inside a pgx transaction and executes afterInsert
// (typically enqueuing a River background job) before committing atomically.
func (r *BunImageRepository) CreateImageWithTx(
	ctx context.Context,
	img *Image,
	afterInsert func(ctx context.Context, tx pgx.Tx) error,
) error {
	if r.pool == nil {
		return errors.New("pgx pool is required for transactional image creation")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		INSERT INTO images (
			id, user_id, original_filename, storage_path, mime_type,
			size_bytes, sha256, width, height, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`,
		img.ID,
		img.UserID,
		img.OriginalFilename,
		img.StoragePath,
		img.MimeType,
		img.SizeBytes,
		img.SHA256,
		img.Width,
		img.Height,
		img.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert image: %w", err)
	}

	if afterInsert != nil {
		if err := afterInsert(ctx, tx); err != nil {
			return err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

func (r *BunImageRepository) GetImageByID(ctx context.Context, id uuid.UUID) (*Image, error) {
	img := new(Image)
	err := r.db.NewSelect().
		Model(img).
		Where("id = ?", id).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return img, nil
}

func (r *BunImageRepository) UpdateImageThumbHash(ctx context.Context, imageID uuid.UUID, thumbHash string) error {
	if r.pool != nil {
		tag, err := r.pool.Exec(ctx, `UPDATE images SET thumbhash = $2 WHERE id = $1`, imageID, thumbHash)
		if err != nil {
			return fmt.Errorf("update image thumbhash: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	}
	res, err := r.db.NewUpdate().
		Model((*Image)(nil)).
		Set("thumbhash = ?", thumbHash).
		Where("id = ?", imageID).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("update image thumbhash: %w", err)
	}
	if rows, err := res.RowsAffected(); err == nil && rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *BunImageRepository) UpsertImageVariant(ctx context.Context, variant *ImageVariant) error {
	_, err := r.db.NewInsert().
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
	variant := new(ImageVariant)
	err := r.db.NewSelect().
		Model(variant).
		Where("image_id = ? AND kind = ?", imageID, kind).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return variant, nil
}

func (r *BunImageRepository) ListImageVariants(ctx context.Context, imageID uuid.UUID) ([]ImageVariant, error) {
	var variants []ImageVariant
	err := r.db.NewSelect().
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
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to query missing variants")
	}

	var cursor any
	if afterID != nil && *afterID != uuid.Nil {
		cursor = *afterID
	}

	rows, err := r.pool.Query(ctx, `
		SELECT i.id
		FROM images i
		LEFT JOIN image_variants iv
			ON iv.image_id = i.id AND iv.kind = ANY($1)
		WHERE ($2::uuid IS NULL OR i.id > $2)
		GROUP BY i.id, i.thumbhash
		HAVING COUNT(DISTINCT iv.kind) < $3 OR i.thumbhash IS NULL OR i.thumbhash = ''
		ORDER BY i.id ASC
		LIMIT $4
	`, requiredKinds, cursor, len(requiredKinds), limit)
	if err != nil {
		return nil, err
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

func (r *BunImageRepository) ListAllImageIDs(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if limit <= 0 {
		limit = 500
	}
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to query image IDs")
	}

	var (
		rows pgx.Rows
		err  error
	)
	if afterID != nil && *afterID != uuid.Nil {
		rows, err = r.pool.Query(ctx, `
			SELECT id
			FROM images
			WHERE id > $1
			ORDER BY id ASC
			LIMIT $2
		`, *afterID, limit)
	} else {
		rows, err = r.pool.Query(ctx, `
			SELECT id
			FROM images
			ORDER BY id ASC
			LIMIT $1
		`, limit)
	}
	if err != nil {
		return nil, err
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

func (r *BunImageRepository) GetImageFilenamesByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	result := make(map[uuid.UUID]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	if r.pool == nil {
		return nil, errors.New("pgx pool is required to query image filenames")
	}

	rows, err := r.pool.Query(ctx, `
		SELECT id, original_filename
		FROM images
		WHERE id = ANY($1)
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id       uuid.UUID
			filename string
		)
		if err := rows.Scan(&id, &filename); err != nil {
			return nil, err
		}
		result[id] = filename
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
