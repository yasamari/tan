package db

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ValidationRepository persists pre-stage validation and classification results.
type ValidationRepository interface {
	UpsertImageValidation(ctx context.Context, v *ImageValidation) error
	GetImageValidation(ctx context.Context, imageID uuid.UUID) (*ImageValidation, error)
	ListImageValidationsByImageIDs(ctx context.Context, imageIDs []uuid.UUID) (map[uuid.UUID]*ImageValidation, error)
	ListImageIDsMissingValidation(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
	ListImageIDsWithPreviewForValidation(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error)
}

// BunValidationRepository implements ValidationRepository using Bun on PostgreSQL.
type BunValidationRepository struct {
	db *bun.DB
}

var _ ValidationRepository = (*BunValidationRepository)(nil)

// NewValidationRepository constructs a BunValidationRepository.
func NewValidationRepository(db *bun.DB) *BunValidationRepository {
	return &BunValidationRepository{db: db}
}

func (r *BunValidationRepository) conn(ctx context.Context) bun.IDB {
	return connFromContext(ctx, r.db)
}

func (r *BunValidationRepository) UpsertImageValidation(ctx context.Context, v *ImageValidation) error {
	now := time.Now().UTC()
	if v.EvaluatedAt.IsZero() {
		v.EvaluatedAt = now
	}
	v.UpdatedAt = now
	if len(v.ClsScores) == 0 {
		v.ClsScores = json.RawMessage("{}")
	}

	_, err := r.conn(ctx).NewInsert().
		Model(v).
		On("CONFLICT (image_id) DO UPDATE").
		Set("real_cls_model_id = EXCLUDED.real_cls_model_id").
		Set("real_cls_label = EXCLUDED.real_cls_label").
		Set("real_cls_score = EXCLUDED.real_cls_score").
		Set("cls_model_id = EXCLUDED.cls_model_id").
		Set("cls_label = EXCLUDED.cls_label").
		Set("cls_score = EXCLUDED.cls_score").
		Set("cls_scores = EXCLUDED.cls_scores").
		Set("decision = EXCLUDED.decision").
		Set("evaluated_at = EXCLUDED.evaluated_at").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("upsert image validation: %w", err)
	}
	return nil
}

func (r *BunValidationRepository) GetImageValidation(ctx context.Context, imageID uuid.UUID) (*ImageValidation, error) {
	return scanOne[ImageValidation](ctx, r.conn(ctx).NewSelect().
		Model((*ImageValidation)(nil)).
		Where("image_id = ?", imageID).
		Limit(1))
}

func (r *BunValidationRepository) ListImageValidationsByImageIDs(ctx context.Context, imageIDs []uuid.UUID) (map[uuid.UUID]*ImageValidation, error) {
	result := make(map[uuid.UUID]*ImageValidation, len(imageIDs))
	if len(imageIDs) == 0 {
		return result, nil
	}
	var rows []ImageValidation
	if err := r.conn(ctx).NewSelect().
		Model(&rows).
		Where("image_id IN (?)", bun.In(imageIDs)).
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list image validations by ids: %w", err)
	}
	for i := range rows {
		row := rows[i]
		result[row.ImageID] = &row
	}
	return result, nil
}

func (r *BunValidationRepository) ListImageIDsMissingValidation(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
	if limit <= 0 {
		limit = 500
	}
	var ids []uuid.UUID
	q := r.conn(ctx).NewSelect().
		Model((*Image)(nil)).
		Column("i.id").
		Join("INNER JOIN image_variants AS iv ON iv.image_id = i.id AND iv.kind = ?", VariantKindPreview).
		Join("LEFT JOIN image_validations AS ivl ON ivl.image_id = i.id").
		Where("i.deleted_at IS NULL AND ivl.image_id IS NULL").
		Order("i.id ASC").
		Limit(int64(limit))
	if afterID != nil && *afterID != uuid.Nil {
		q = q.Where("i.id > ?", *afterID)
	}
	if err := q.Scan(ctx, &ids); err != nil {
		return nil, fmt.Errorf("query unvalidated images: %w", err)
	}
	return ids, nil
}

func (r *BunValidationRepository) ListImageIDsWithPreviewForValidation(ctx context.Context, afterID *uuid.UUID, limit int) ([]uuid.UUID, error) {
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
		return nil, fmt.Errorf("query preview images for validation: %w", err)
	}
	return ids, nil
}
