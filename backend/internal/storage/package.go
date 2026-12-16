package storage

import (
	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/imaging"
)

// Package provides the local filesystem image storage service.
var Package = do.Package(
	do.Lazy(provideLocalStorage),
	do.Bind[*LocalStorage, Store](),
)

func provideLocalStorage(i do.Injector) (*LocalStorage, error) {
	cfg := do.MustInvoke[config.Config](i)
	proc := do.MustInvoke[imaging.Processor](i)
	return NewLocalStorageWithProcessor(cfg.StorageDir, proc)
}
