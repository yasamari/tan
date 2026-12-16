package db

import (
	"context"
	"time"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
)

// Package provides the database handle and repository implementations.
var Package = do.Package(
	do.Lazy(provideHandle),
	do.Lazy(provideAuthRepository),
	do.Bind[*BunAuthRepository, AuthRepository](),
	do.Lazy(provideImageRepository),
	do.Bind[*BunImageRepository, ImageRepository](),
	do.Lazy(provideTagRepository),
	do.Bind[*BunTagRepository, TagRepository](),
	do.Lazy(provideVectorIndexRepository),
	do.Bind[*BunVectorIndexRepository, VectorIndexRepository](),
)

func provideHandle(i do.Injector) (*Handle, error) {
	cfg := do.MustInvoke[config.Config](i)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return Open(ctx, cfg)
}

func provideAuthRepository(i do.Injector) (*BunAuthRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewAuthRepository(h.Bun), nil
}

func provideImageRepository(i do.Injector) (*BunImageRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewImageRepository(h.Bun, h.Pool), nil
}

func provideTagRepository(i do.Injector) (*BunTagRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewTagRepository(h.Bun, h.Pool), nil
}

func provideVectorIndexRepository(i do.Injector) (*BunVectorIndexRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewVectorIndexRepository(h.Pool), nil
}
