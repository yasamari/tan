package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/yasamari/tan/backend/internal/db"
)

// Repository persists global app settings and broadcasts change notifications.
type Repository interface {
	List(ctx context.Context) ([]db.AppSetting, error)
	UpsertAndNotify(ctx context.Context, key string, value json.RawMessage) (time.Time, error)
	DeleteAndNotify(ctx context.Context, key string) error
}

// BunRepository implements Repository using PostgreSQL via Bun.
type BunRepository struct {
	db *bun.DB
}

var _ Repository = (*BunRepository)(nil)

// NewRepository constructs a BunRepository.
func NewRepository(dbHandle *bun.DB) *BunRepository {
	return &BunRepository{db: dbHandle}
}

func (r *BunRepository) List(ctx context.Context) ([]db.AppSetting, error) {
	var rows []db.AppSetting
	err := r.db.NewSelect().
		Model(&rows).
		OrderExpr("key ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app_settings: %w", err)
	}
	return rows, nil
}

func (r *BunRepository) UpsertAndNotify(ctx context.Context, key string, value json.RawMessage) (time.Time, error) {
	now := time.Now().UTC()
	err := r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		row := &db.AppSetting{
			Key:       key,
			Value:     value,
			UpdatedAt: now,
		}
		_, err := tx.NewInsert().
			Model(row).
			On("CONFLICT (key) DO UPDATE").
			Set("value = EXCLUDED.value").
			Set("updated_at = EXCLUDED.updated_at").
			Returning("updated_at").
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("upsert app_setting %q: %w", key, err)
		}
		if _, err := tx.ExecContext(ctx, "SELECT pg_notify(?, ?)", NotifyChannel, key); err != nil {
			return fmt.Errorf("notify app_setting %q: %w", key, err)
		}
		now = row.UpdatedAt
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return now, nil
}

func (r *BunRepository) DeleteAndNotify(ctx context.Context, key string) error {
	return r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*db.AppSetting)(nil)).Where("key = ?", key).Exec(ctx); err != nil {
			return fmt.Errorf("delete app_setting %q: %w", key, err)
		}
		if _, err := tx.ExecContext(ctx, "SELECT pg_notify(?, ?)", NotifyChannel, key); err != nil {
			return fmt.Errorf("notify app_setting %q: %w", key, err)
		}
		return nil
	})
}
