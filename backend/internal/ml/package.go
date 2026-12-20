package ml

import (
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
)

// Package provides the shared ONNX Runtime manager and Hugging Face asset client.
var Package = do.Package(
	do.Lazy(provideRuntime),
	do.Lazy(provideHubClient),
)

func provideRuntime(i do.Injector) (*Runtime, error) {
	cfg := do.MustInvoke[config.Config](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewRuntime(cfg.ONNX, logger), nil
}

func provideHubClient(i do.Injector) (*HubClient, error) {
	cfg := do.MustInvoke[config.Config](i)
	return NewHubClient(cfg.ONNX.ModelCacheDir, cfg.ONNX.HFToken), nil
}
