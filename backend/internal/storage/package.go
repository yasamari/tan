package storage

import (
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
)

// Package provides the local filesystem blob storage service.
var Package = do.Package(
	do.Lazy(provideLocalStorage),
	do.Bind[*LocalStorage, Store](),
)

func provideLocalStorage(i do.Injector) (*LocalStorage, error) {
	cfg := do.MustInvoke[config.Config](i)
	store, err := NewLocalStorage(cfg.Storage.Dir)
	if err != nil {
		return nil, err
	}
	if removed := store.SweepStaleStagingFiles(); removed > 0 {
		if logger, lErr := do.Invoke[*slog.Logger](i); lErr == nil && logger != nil {
			logger.Info("swept stale storage staging files", "count", removed)
		}
	}
	return store, nil
}
