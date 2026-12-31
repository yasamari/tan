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
	do.Bind[*BunTagIndexRepository, TagIndexRepository](),
	do.Lazy(providePostRepository),
	do.Bind[*BunPostRepository, PostRepository](),
	do.Lazy(provideValidationRepository),
	do.Bind[*BunValidationRepository, ValidationRepository](),
	do.Lazy(provideImportRepository),
	do.Bind[*BunImportRepository, ImportRepository](),
	do.Lazy(provideSavedSearchRepository),
	do.Bind[*BunSavedSearchRepository, SavedSearchRepository](),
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
	return NewVectorIndexRepository(h.Bun), nil
}

func provideTagIndexRepository(i do.Injector) (*BunTagIndexRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewTagIndexRepository(h.Bun), nil
}

func providePostRepository(i do.Injector) (*BunPostRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewPostRepository(h.Bun), nil
}

func provideValidationRepository(i do.Injector) (*BunValidationRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewValidationRepository(h.Bun), nil
}

func provideImportRepository(i do.Injector) (*BunImportRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewImportRepository(h.Bun), nil
}

func provideSavedSearchRepository(i do.Injector) (*BunSavedSearchRepository, error) {
	h := do.MustInvoke[*Handle](i)
	return NewSavedSearchRepository(h.Bun), nil
}
