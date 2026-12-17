package db

import (
	"context"
	"database/sql"

	"github.com/uptrace/bun"
)

type txContextKey struct{}

// Transactor executes work inside a database transaction propagated via context.
type Transactor interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// TxFromContext extracts an active Bun transaction from ctx if present.
func TxFromContext(ctx context.Context) (bun.Tx, bool) {
	tx, ok := ctx.Value(txContextKey{}).(bun.Tx)
	return tx, ok
}

// ContextWithTx returns a child context carrying tx for downstream repositories and River job inserts.
func ContextWithTx(ctx context.Context, tx bun.Tx) context.Context {
	return context.WithValue(ctx, txContextKey{}, tx)
}

// BunTransactor implements Transactor using *bun.DB.
type BunTransactor struct {
	db *bun.DB
}

var _ Transactor = (*BunTransactor)(nil)

// NewTransactor constructs a BunTransactor backed by db.
func NewTransactor(db *bun.DB) *BunTransactor {
	return &BunTransactor{db: db}
}

// RunInTx runs fn inside a transaction stored in ctx.
// If ctx already carries an active transaction, fn runs within that transaction without nesting.
func (t *BunTransactor) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := TxFromContext(ctx); ok {
		return fn(ctx)
	}
	return t.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return fn(ContextWithTx(ctx, tx))
	})
}

func connFromContext(ctx context.Context, db *bun.DB) bun.IDB {
	if tx, ok := TxFromContext(ctx); ok {
		return tx
	}
	return db
}

func runInTx(ctx context.Context, db *bun.DB, opts *sql.TxOptions, fn func(ctx context.Context, tx bun.IDB) error) error {
	if tx, ok := TxFromContext(ctx); ok {
		return fn(ctx, tx)
	}
	return db.RunInTx(ctx, opts, func(ctx context.Context, tx bun.Tx) error {
		return fn(ContextWithTx(ctx, tx), tx)
	})
}
