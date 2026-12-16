package imaging

import (
	"log/slog"

	"github.com/samber/do/v2"
)

// Package provides the image processing service backed by libvips.
var Package = do.Package(
	do.Lazy(provideVipsProcessor),
	do.Bind[*VipsProcessor, Processor](),
)

func provideVipsProcessor(i do.Injector) (*VipsProcessor, error) {
	logger := do.MustInvoke[*slog.Logger](i)
	return NewVipsProcessor(logger), nil
}
