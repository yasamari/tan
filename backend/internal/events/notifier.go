package events

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/uptrace/bun"

	"github.com/yasamari/tan/backend/internal/db"
)

// Notifier publishes notifications over PostgreSQL NOTIFY.
type Notifier interface {
	Notify(ctx context.Context, channel, payload string) error
	NotifyJSON(ctx context.Context, channel string, payload any) error
	NotifyImageEvent(ctx context.Context, ev ImageEvent) error
	NotifyImportEvent(ctx context.Context, ev ImportEvent) error
}

// BunNotifier emits PostgreSQL NOTIFY messages, automatically participating in
// any active transaction stored in ctx via db.TxFromContext.
type BunNotifier struct {
	db *bun.DB
}

var _ Notifier = (*BunNotifier)(nil)

// NewNotifier constructs a BunNotifier.
func NewNotifier(dbHandle *bun.DB) *BunNotifier {
	return &BunNotifier{db: dbHandle}
}

func (n *BunNotifier) Notify(ctx context.Context, channel, payload string) error {
	if n == nil || n.db == nil {
		return nil
	}
	if len(payload) > MaxNotifyPayloadBytes {
		return fmt.Errorf("notify payload for %q exceeds %d bytes", channel, MaxNotifyPayloadBytes)
	}

	var conn bun.IDB = n.db
	if tx, ok := db.TxFromContext(ctx); ok {
		conn = tx
	}
	if _, err := conn.ExecContext(ctx, "SELECT pg_notify(?, ?)", channel, payload); err != nil {
		return fmt.Errorf("notify %q: %w", channel, err)
	}
	return nil
}

func (n *BunNotifier) NotifyJSON(ctx context.Context, channel string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal notify payload for %q: %w", channel, err)
	}
	return n.Notify(ctx, channel, string(raw))
}

func (n *BunNotifier) NotifyImageEvent(ctx context.Context, ev ImageEvent) error {
	ev.Error = truncateUTF8(strings.TrimSpace(ev.Error), 512)
	raw, err := MarshalImageEvent(ev)
	if err != nil {
		return fmt.Errorf("marshal image event %q: %w", ev.Type, err)
	}
	return n.Notify(ctx, ChannelImageEvents, string(raw))
}

func (n *BunNotifier) NotifyImportEvent(ctx context.Context, ev ImportEvent) error {
	ev.Error = truncateUTF8(strings.TrimSpace(ev.Error), 512)
	raw, err := MarshalImportEvent(ev)
	if err != nil {
		return fmt.Errorf("marshal import event %q: %w", ev.Type, err)
	}
	return n.Notify(ctx, ChannelImportEvents, string(raw))
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	prev := 0
	for i := range s {
		if i > maxBytes {
			return s[:prev]
		}
		prev = i
	}
	return s[:prev]
}
