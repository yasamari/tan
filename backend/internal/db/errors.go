package db

import (
	"context"
	"database/sql"
	"errors"

	"github.com/uptrace/bun"
)

var ErrNotFound = errors.New("record not found")

// scanOne runs a select query expected to return at most one row and maps sql.ErrNoRows to ErrNotFound.
func scanOne[T any](ctx context.Context, q *bun.SelectQuery) (*T, error) {
	var row T
	if err := q.Scan(ctx, &row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}
