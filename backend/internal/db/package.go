package db

import (
	"context"
	"time"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
)

// Package provides the database handle, transactor, and repository implementations.
var Package = do.Package(
	do.Lazy(provideHandle),
	do.Lazy(provideTransactor),
	do.Bind[*BunTransactor, Transactor](),
	do.Lazy(provideImageRepository),
	do.Bind[*BunImageRepository, ImageRepository](),
	do.Lazy(provideTagRepository),
	do.Bind[*BunTagRepository, TagRepository](),
	do.Lazy(provideVectorIndexRepository),
	do.Bind[*BunVectorIndexRepository, VectorIndexRepository](),
	do.Lazy(provideTagIndexRepository),
	do.Bind[*PgxTagIndexRepository, TagIndexRepository](),
)

func provideHandle(i do.Injector) (*Handle, error) {
	cfg := do.MustInvoke[config.Config](i)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return Open(ctx, cfg)
}

func provideTransactor(i do.Injector) (*BunTransactor, error) {
	h := do.MustInvoke[*Handle](i)
	return NewTransactor(h.Bun), nil
}

func provideImageRepository(i do.Injector) (*BunImageRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewImageRepository(h.Bun), nil
}

func provideTagRepository(i do.Injector) (*BunTagRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewTagRepository(h.Bun), nil
}

func provideVectorIndexRepository(i do.Injector) (*BunVectorIndexRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewVectorIndexRepository(h.Pool), nil
}

func provideTagIndexRepository(i do.Injector) (*PgxTagIndexRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewTagIndexRepository(h.Pool), nil
}
