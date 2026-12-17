package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samber/do/v2"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

type testHarness struct {
	Injector  *do.RootScope
	Router    *api.Router
	AuthRepo  *testutil.MemoryAuthRepo
	ImageRepo *testutil.MemoryImageRepo
	TagRepo   *testutil.MemoryTagRepo
}

func setupTestRouter(t *testing.T, cfg config.Config, overrides ...func(do.Injector)) *testHarness {
	t.Helper()

	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:8080"
	}
	if cfg.CookieName == "" {
		cfg.CookieName = "tan_session"
	}
	if cfg.SessionTTL == 0 {
		cfg.SessionTTL = 24 * time.Hour
	}
	if cfg.StorageDir == "" {
		cfg.StorageDir = t.TempDir()
	}
	if cfg.MaxUploadBytes == 0 {
		cfg.MaxUploadBytes = 50 * 1024 * 1024
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authRepo := testutil.NewMemoryAuthRepo()
	imageRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imageRepo)

	inj := do.New(
		do.Eager(cfg),
		do.Eager(logger),
		imaging.Package,
		storage.Package,
		auth.Package,
		media.Package,
		api.Package,
	)
	do.OverrideValue[db.AuthRepository](inj, authRepo)
	do.OverrideValue[db.ImageRepository](inj, imageRepo)
	do.OverrideValue[db.TagRepository](inj, tagRepo)
	do.OverrideValue[db.Transactor](inj, imageRepo)
	do.OverrideValue[api.Pinger](inj, authRepo)
	do.OverrideValue[media.VariantJobEnqueuer](inj, nil)
	do.OverrideValue[jobs.AdminService](inj, nil)
	do.OverrideValue(inj, api.NewRateLimiter(10, 50))
	do.Bind[*auth.Service, api.AuthService]()(inj)
	do.Bind[*media.Service, api.MediaService]()(inj)

	for _, fn := range overrides {
		if fn != nil {
			fn(inj)
		}
	}

	router, err := do.Invoke[*api.Router](inj)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = inj.Shutdown()
	})

	return &testHarness{
		Injector:  inj,
		Router:    router,
		AuthRepo:  authRepo,
		ImageRepo: imageRepo,
		TagRepo:   tagRepo,
	}
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "192.0.2.10:12345"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func doMultipartUpload(t *testing.T, h http.Handler, filename string, payload []byte, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, err = part.Write(payload)
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/images", &body)
	req.RemoteAddr = "192.0.2.10:12345"
	req.Header.Set("Content-Type", writer.FormDataContentType())
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}
