package db

import (
	"context"

	"github.com/uptrace/bun"
)

// ImageRepository abstracts persistence operations for uploaded image records.
type ImageRepository interface {
	CreateImage(ctx context.Context, img *Image) error
}

// BunImageRepository implements ImageRepository using Bun and PostgreSQL.
type BunImageRepository struct {
	db *bun.DB
}

// NewImageRepository returns a Bun-backed ImageRepository.
func NewImageRepository(db *bun.DB) *BunImageRepository {
	return &BunImageRepository{db: db}
}

func (r *BunImageRepository) CreateImage(ctx context.Context, img *Image) error {
	_, err := r.db.NewInsert().Model(img).Exec(ctx)
	return err
}
