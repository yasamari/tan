package importer

import (
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/importer/parser"
)

// Package provides the gallery-dl Runner, site metadata parser registry, credential cipher, and import service.
var Package = do.Package(
	do.Lazy(provideCredentialCipher),
	do.Lazy(provideRunner),
	do.Lazy(provideParserRegistry),
	do.Lazy(provideService),
)

func provideCredentialCipher(i do.Injector) (*CredentialCipher, error) {
	cfg := do.MustInvoke[config.Config](i)
	return NewCredentialCipher(cfg.Auth.SecretKey, cfg.Auth.PasswordHash)
}

func provideRunner(i do.Injector) (*Runner, error) {
	cfg := do.MustInvoke[config.Config](i)
	logger := do.MustInvoke[*slog.Logger](i)
	r := NewRunner(cfg.DB, cfg.Import, logger)
	if dir := strings.TrimSpace(cfg.Storage.Dir); dir != "" {
		r.SetWorkRoot(filepath.Join(dir, ".tmp", "imports"))
		r.SweepStaleTempDirs()
	}
	return r, nil
}

func provideParserRegistry(_ do.Injector) (*parser.Registry, error) {
	return parser.DefaultRegistry(), nil
}

func provideService(i do.Injector) (*Service, error) {
	repo := do.MustInvoke[db.ImportRepository](i)
	enqueuer := do.MustInvoke[ImportJobEnqueuer](i)
	cipher := do.MustInvoke[*CredentialCipher](i)
	logger := do.MustInvoke[*slog.Logger](i)
	var notifier events.Notifier
	if n, err := do.Invoke[events.Notifier](i); err == nil {
		notifier = n
	}
	svc := NewService(repo, enqueuer, notifier, cipher, logger)
	if tx, err := do.Invoke[db.Transactor](i); err == nil {
		svc.SetTransactor(tx)
	}
	return svc, nil
}
