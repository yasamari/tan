package app_test

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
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

const testPasswordHash = "$2b$12$JVZ7LQcY8/gSh0sKWFPr5.441z7oqMkmTUOC72T3r0..y8LWe1.Si"

type failingShutdowner struct {
	err error
}

func (f *failingShutdowner) Shutdown(_ context.Context) error {
	return f.err
}

type stubPinger struct{}

func (stubPinger) Ping(context.Context) error { return nil }

// Stubs embed their interfaces so only the non-nil router dependency checks are exercised.
type stubAuthService struct{ api.AuthService }

func (stubAuthService) Authenticate(_ context.Context, _ string) (*auth.AuthenticatedSession, error) {
	return &auth.AuthenticatedSession{ExpiresAt: time.Now().Add(time.Hour)}, nil
}

type stubImageService struct{ api.ImageService }
type stubLibraryService struct{ api.LibraryService }
type stubTagService struct{ api.TagService }
type stubAdminJobService struct{ jobs.AdminJobService }
type stubSettingsService struct{ api.SettingsService }
type stubImportService struct{ api.ImportService }
type stubEmbeddingStats struct{ api.EmbeddingStatsProvider }

func syntheticDBHandle(t *testing.T) *db.Handle {
	t.Helper()
	dsn := "postgres://tan:tan@127.0.0.1:1/tan?sslmode=disable"
	sqlDB, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	pool, err := pgxpool.New(context.Background(), dsn)
	require.NoError(t, err)
	return &db.Handle{SQL: sqlDB, Pool: pool}
}

func invokedNames(inj *do.RootScope) map[string]struct{} {
	out := make(map[string]struct{})
	for _, desc := range inj.ListInvokedServices() {
		out[desc.Service] = struct{}{}
	}
	return out
}

func TestNewContainer_FrontendOnlySkipsDBAndStorage(t *testing.T) {
	staticDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("<!doctype html><title>tan</title>"), 0o644))

	cfg := config.Config{
		HTTP: config.HTTPConfig{
			ListenAddr:     "127.0.0.1:8080",
			StaticDir:      staticDir,
			EnableFrontend: true,
			EnableAPI:      false,
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	inj := app.NewContainer(cfg, logger)
	srv, err := do.Invoke[*http.Server](inj)
	require.NoError(t, err)
	require.NotNil(t, srv)

	invoked := invokedNames(inj)
	for _, name := range []string{
		do.NameOf[*db.Handle](),
		do.NameOf[*storage.LocalStorage](),
		do.NameOf[*jobs.JobRuntime](),
		do.NameOf[*jobs.JobEnqueuer](),
		do.NameOf[*auth.Service](),
		do.NameOf[*media.ImageService](),
		do.NameOf[*media.LibraryService](),
		do.NameOf[*media.TagService](),
	} {
		assert.NotContains(t, invoked, name)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	require.NoError(t, app.Shutdown(inj, 5*time.Second))
}

func TestNewContainer_APIOnlyCreatesNoWorkerClient(t *testing.T) {
	cfg := config.Config{
		HTTP: config.HTTPConfig{
			ListenAddr: "127.0.0.1:8080",
			EnableAPI:  true,
		},
		Auth: config.AuthConfig{
			PasswordHash: testPasswordHash,
			CookieName:   "tan_session",
			SessionTTL:   24 * time.Hour,
		},
		Worker: config.WorkerConfig{
			EnableImageVariantWorker: false,
			EnableValidationWorker:   false,
			EnableTaggerWorker:       false,
			EnableImportWorker:       false,
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	inj := app.NewContainer(cfg, logger)

	do.OverrideValue[api.Pinger](inj, stubPinger{})
	do.OverrideValue[api.ImageService](inj, stubImageService{})
	do.OverrideValue[api.LibraryService](inj, stubLibraryService{})
	do.OverrideValue[api.TagService](inj, stubTagService{})
	do.OverrideValue[jobs.AdminJobService](inj, stubAdminJobService{})
	do.OverrideValue[api.SettingsService](inj, stubSettingsService{})
	do.OverrideValue[api.ImportService](inj, stubImportService{})
	do.OverrideValue[api.EmbeddingStatsProvider](inj, stubEmbeddingStats{})

	srv, err := do.Invoke[*http.Server](inj)
	require.NoError(t, err)
	require.NotNil(t, srv)

	invoked := invokedNames(inj)
	assert.Contains(t, invoked, do.NameOf[*auth.Service]())
	assert.NotContains(t, invoked, do.NameOf[*jobs.JobRuntime]())
	assert.NotContains(t, invoked, do.NameOf[*jobs.JobEnqueuer]())
	assert.NotContains(t, invoked, do.NameOf[*db.Handle]())
	assert.NotContains(t, invoked, do.NameOf[*media.ImageService]())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	require.NoError(t, app.Shutdown(inj, 5*time.Second))
}

func TestNewContainer_WorkerOnlySkipsHTTPAndAuth(t *testing.T) {
	storageDir := t.TempDir()
	cfg := config.Config{
		HTTP: config.HTTPConfig{
			EnableFrontend: false,
			EnableAPI:      false,
		},
		Storage: config.StorageConfig{
			Dir: storageDir,
		},
		Worker: config.WorkerConfig{
			EnableImageVariantWorker: true,
			ImageVariantConcurrency:  1,
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	inj := app.NewContainer(cfg, logger)

	imageRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imageRepo)
	do.OverrideValue[*db.Handle](inj, syntheticDBHandle(t))
	do.OverrideValue[db.ImageRepository](inj, imageRepo)
	do.OverrideValue[db.TagRepository](inj, tagRepo)
	do.OverrideValue[api.EmbeddingStatsProvider](inj, tagRepo)
	do.OverrideValue[db.Transactor](inj, imageRepo)

	runtime, err := do.Invoke[*jobs.JobRuntime](inj)
	require.NoError(t, err)
	require.NotNil(t, runtime)

	enqueuer, err := do.Invoke[*jobs.JobEnqueuer](inj)
	require.NoError(t, err)
	require.NotNil(t, enqueuer)

	store, err := do.Invoke[storage.Store](inj)
	require.NoError(t, err)
	require.NotNil(t, store)
	_, err = os.Stat(storageDir)
	require.NoError(t, err)

	invoked := invokedNames(inj)
	assert.NotContains(t, invoked, do.NameOf[*http.Server]())
	assert.NotContains(t, invoked, do.NameOf[*api.Router]())
	assert.NotContains(t, invoked, do.NameOf[*auth.Service]())
	assert.NotContains(t, invoked, do.NameOf[*media.ImageService]())
	assert.NotContains(t, invoked, do.NameOf[*jobs.AdminService]())

	require.NoError(t, runtime.Stop(context.Background()))
	require.NoError(t, app.Shutdown(inj, 5*time.Second))
}

func TestNewContainer_APIAndWorkerCoLocated(t *testing.T) {
	cfg := config.Config{
		HTTP: config.HTTPConfig{
			ListenAddr: "127.0.0.1:8080",
			EnableAPI:  true,
		},
		Storage: config.StorageConfig{
			Dir: t.TempDir(),
		},
		Auth: config.AuthConfig{
			PasswordHash: testPasswordHash,
			CookieName:   "tan_session",
			SessionTTL:   24 * time.Hour,
		},
		Worker: config.WorkerConfig{
			EnableImageVariantWorker: true,
			ImageVariantConcurrency:  1,
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	inj := app.NewContainer(cfg, logger)

	imageRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imageRepo)
	do.OverrideValue[*db.Handle](inj, syntheticDBHandle(t))
	do.OverrideValue[db.ImageRepository](inj, imageRepo)
	do.OverrideValue[db.TagRepository](inj, tagRepo)
	do.OverrideValue[api.EmbeddingStatsProvider](inj, tagRepo)
	do.OverrideValue[db.Transactor](inj, imageRepo)
	do.OverrideValue[api.Pinger](inj, stubPinger{})

	srv, err := do.Invoke[*http.Server](inj)
	require.NoError(t, err)
	require.NotNil(t, srv)

	runtime, err := do.Invoke[*jobs.JobRuntime](inj)
	require.NoError(t, err)
	require.NotNil(t, runtime)

	enqueuer, err := do.Invoke[*jobs.JobEnqueuer](inj)
	require.NoError(t, err)
	require.NotNil(t, enqueuer)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	invoked := invokedNames(inj)
	assert.Contains(t, invoked, do.NameOf[*auth.Service]())
	assert.Contains(t, invoked, do.NameOf[*media.ImageService]())
	assert.Contains(t, invoked, do.NameOf[*jobs.JobRuntime]())

	require.NoError(t, runtime.Stop(context.Background()))
	require.NoError(t, app.Shutdown(inj, 5*time.Second))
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

func TestShutdown_ClosesActiveSSEConnectionsPromptly(t *testing.T) {
	cfg := config.Config{
		HTTP: config.HTTPConfig{
			ListenAddr: "127.0.0.1:0",
			EnableAPI:  true,
		},
		Auth: config.AuthConfig{
			PasswordHash: testPasswordHash,
			CookieName:   "tan_session",
			SessionTTL:   24 * time.Hour,
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	inj := app.NewContainer(cfg, logger)

	do.OverrideValue[api.AuthService](inj, stubAuthService{})
	do.OverrideValue[api.Pinger](inj, stubPinger{})
	do.OverrideValue[api.ImageService](inj, stubImageService{})
	do.OverrideValue[api.LibraryService](inj, stubLibraryService{})
	do.OverrideValue[api.TagService](inj, stubTagService{})
	do.OverrideValue[jobs.AdminJobService](inj, stubAdminJobService{})
	do.OverrideValue[api.SettingsService](inj, stubSettingsService{})
	do.OverrideValue[api.ImportService](inj, stubImportService{})
	do.OverrideValue[api.EmbeddingStatsProvider](inj, stubEmbeddingStats{})

	srv, err := do.Invoke[*http.Server](inj)
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	serveErrCh := make(chan error, 1)
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			serveErrCh <- serveErr
		}
		close(serveErrCh)
	}()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String()+"/api/v1/events", nil)
	require.NoError(t, err)
	req.AddCookie(&http.Cookie{Name: "tan_session", Value: "test-token"})

	resp, err := (&http.Client{}).Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	reader := bufio.NewReader(resp.Body)
	line1, err := reader.ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "event: ready\n", line1)
	line2, err := reader.ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "data: {}\n", line2)
	_, err = reader.ReadString('\n')
	require.NoError(t, err)

	start := time.Now()
	require.NoError(t, app.Shutdown(inj, 2*time.Second))
	assert.Less(t, time.Since(start), time.Second)

	_, err = reader.ReadString('\n')
	assert.ErrorIs(t, err, io.EOF)
	assert.NoError(t, <-serveErrCh)
}
