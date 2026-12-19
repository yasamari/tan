package tagger

import (
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
)

// Package provides the default tagger service implementation.
var Package = do.Package(
	do.Lazy(providePixAIV1Tagger),
	do.Bind[*PixAIV1Tagger, Tagger](),
)

func providePixAIV1Tagger(i do.Injector) (*PixAIV1Tagger, error) {
	cfg := do.MustInvoke[config.Config](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewPixAIV1Tagger(cfg.Tagger, logger), nil
}
