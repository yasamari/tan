package storage

import (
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
	return NewLocalStorage(cfg.Storage.Dir)
}
