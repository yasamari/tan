package jobs

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

type riverJobCount struct {
	QueueName string `bun:"queue"`
	State     string `bun:"state"`
	Count     int64  `bun:"count"`
}

// ensureRiverQueueRow inserts a missing River queue row so pausing succeeds before any worker starts.
func ensureRiverQueueRow(ctx context.Context, db *bun.DB, queueName string) error {
	if _, err := db.ExecContext(ctx, `
		INSERT INTO river_queue (name, created_at, metadata, paused_at, updated_at)
		VALUES (?, NOW(), '{}'::jsonb, NULL, NOW())
		ON CONFLICT (name) DO NOTHING
	`, queueName); err != nil {
		return fmt.Errorf("ensure river queue row: %w", err)
	}
	return nil
}

func loadRiverJobCounts(ctx context.Context, db *bun.DB, queueNames []string) ([]riverJobCount, error) {
	var counts []riverJobCount
	if err := db.NewSelect().
		Table("river_job").
		ColumnExpr("queue, state::text AS state, COUNT(*) AS count").
		Where("queue IN (?)", bun.In(queueNames)).
		Group("queue", "state").
		Scan(ctx, &counts); err != nil {
		return nil, fmt.Errorf("count river jobs by task: %w", err)
	}
	return counts, nil
}
