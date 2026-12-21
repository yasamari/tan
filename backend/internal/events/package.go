package events

import (
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/db"
)

// Package provides the shared PostgreSQL LISTEN/NOTIFY listener, notifier, and SSE broadcast hub.
var Package = do.Package(
	do.Lazy(provideListener),
	do.Lazy(provideNotifier),
	do.Bind[*BunNotifier, Notifier](),
	do.Lazy(provideHub),
)

func provideListener(i do.Injector) (*Listener, error) {
	h := do.MustInvoke[*db.Handle](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewListener(h.Pool, logger), nil
}

func provideNotifier(i do.Injector) (*BunNotifier, error) {
	h := do.MustInvoke[*db.Handle](i)
	return NewNotifier(h.Bun), nil
}

func provideHub(i do.Injector) (*Hub, error) {
	logger := do.MustInvoke[*slog.Logger](i)
	return NewHub(logger), nil
}
