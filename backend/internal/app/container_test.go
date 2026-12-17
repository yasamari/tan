package app_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samber/do/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/app"
	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

type failingShutdowner struct {
	err error
}

func (f *failingShutdowner) Shutdown(_ context.Context) error {
	return f.err
}

func TestNewContainer_FrontendOnlySkipsDBAndStorage(t *testing.T) {
	staticDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("<!doctype html><title>tan</title>"), 0o644))

	cfg := config.Config{
		ListenAddr:     "127.0.0.1:8080",
		StaticDir:      staticDir,
		EnableFrontend: true,
		EnableAPI:      false,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	inj := app.NewContainer(cfg, logger)
	srv, err := do.Invoke[*http.Server](inj)
	require.NoError(t, err)
	require.NotNil(t, srv)

	invoked := make(map[string]struct{})
	for _, desc := range inj.ListInvokedServices() {
		invoked[desc.Service] = struct{}{}
	}

	assert.NotContains(t, invoked, do.NameOf[*db.Handle]())
	assert.NotContains(t, invoked, do.NameOf[*storage.LocalStorage]())
	assert.NotContains(t, invoked, do.NameOf[*jobs.Manager]())
	assert.NotContains(t, invoked, do.NameOf[*auth.Service]())
	assert.NotContains(t, invoked, do.NameOf[*media.Service]())

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	require.NoError(t, app.Shutdown(inj, 5*time.Second))
}

func TestNewContainer_CloneWithOverrides(t *testing.T) {
	cfg := config.Config{
		ListenAddr:        "127.0.0.1:8080",
		CookieName:        "tan_session",
		SessionTTL:        24 * time.Hour,
		AllowRegistration: true,
		StorageDir:        t.TempDir(),
		MaxUploadBytes:    10 * 1024 * 1024,
		EnableAPI:         true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	base := app.NewContainer(cfg, logger)
	testInj := base.Clone()

	authRepo := testutil.NewMemoryAuthRepo()
	imageRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imageRepo)
	do.OverrideValue[db.AuthRepository](testInj, authRepo)
	do.OverrideValue[db.ImageRepository](testInj, imageRepo)
	do.OverrideValue[db.TagRepository](testInj, tagRepo)
	do.OverrideValue[db.Transactor](testInj, imageRepo)
	do.OverrideValue[api.Pinger](testInj, authRepo)
	do.OverrideValue[media.VariantJobEnqueuer](testInj, nil)
	do.OverrideValue[jobs.AdminService](testInj, nil)

	srv, err := do.Invoke[*http.Server](testInj)
	require.NoError(t, err)
	require.NotNil(t, srv)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	require.NoError(t, app.Shutdown(testInj, 5*time.Second))
}

func TestNewOpenAPIContainer(t *testing.T) {
	cfg := config.Config{
		ListenAddr:     "127.0.0.1:8080",
		CookieName:     "tan_session",
		SessionTTL:     720 * time.Hour,
		StorageDir:     "./.data/storage",
		MaxUploadBytes: 50 * 1024 * 1024,
		EnableAPI:      true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	inj := app.NewOpenAPIContainer(cfg, logger)
	router, err := do.Invoke[*api.Router](inj)
	require.NoError(t, err)
	require.NotNil(t, router)
	require.NotNil(t, router.API)

	yamlBytes, err := router.API.OpenAPI().DowngradeYAML()
	require.NoError(t, err)
	assert.Contains(t, string(yamlBytes), "openapi: 3.0.3")

	invoked := make(map[string]struct{})
	for _, desc := range inj.ListInvokedServices() {
		invoked[desc.Service] = struct{}{}
	}
	assert.NotContains(t, invoked, do.NameOf[*db.Handle]())
	assert.NotContains(t, invoked, do.NameOf[*storage.LocalStorage]())
}

func TestShutdown_JoinsErrors(t *testing.T) {
	inj := do.New()
	sentinel := errors.New("boom during shutdown")
	do.ProvideValue(inj, &failingShutdowner{err: sentinel})

	_, err := do.Invoke[*failingShutdowner](inj)
	require.NoError(t, err)

	err = app.Shutdown(inj, 5*time.Second)
	require.ErrorIs(t, err, sentinel)
}
