package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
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

const (
	testPassword     = "test-password"
	testPasswordHash = "$2b$12$JVZ7LQcY8/gSh0sKWFPr5.441z7oqMkmTUOC72T3r0..y8LWe1.Si"
)

type testHarness struct {
	Injector  *do.RootScope
	Router    *api.Router
	ImageRepo *testutil.MemoryImageRepo
	TagRepo   *testutil.MemoryTagRepo
}

type fakePinger struct{}

func (fakePinger) Ping(context.Context) error { return nil }

type fakeVariantEnqueuer struct {
	ids []uuid.UUID
}

func (f *fakeVariantEnqueuer) EnqueueImageVariants(_ context.Context, imageID uuid.UUID) error {
	f.ids = append(f.ids, imageID)
	return nil
}

func setupTestRouter(t *testing.T, cfg config.Config, overrides ...func(do.Injector)) *testHarness {
	t.Helper()

	if cfg.HTTP.ListenAddr == "" {
		cfg.HTTP.ListenAddr = "127.0.0.1:8080"
	}
	if cfg.Auth.CookieName == "" {
		cfg.Auth.CookieName = "tan_session"
	}
	if cfg.Auth.SessionTTL == 0 {
		cfg.Auth.SessionTTL = 24 * time.Hour
	}
	if cfg.Auth.PasswordHash == "" {
		cfg.Auth.PasswordHash = testPasswordHash
	}
	if cfg.Storage.Dir == "" {
		cfg.Storage.Dir = t.TempDir()
	}
	if cfg.Storage.MaxUploadBytes == 0 {
		cfg.Storage.MaxUploadBytes = 50 * 1024 * 1024
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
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
	do.OverrideValue[db.ImageRepository](inj, imageRepo)
	do.OverrideValue[db.TagRepository](inj, tagRepo)
	do.OverrideValue[db.Transactor](inj, imageRepo)
	do.OverrideValue[api.Pinger](inj, fakePinger{})
	do.OverrideValue[media.VariantJobEnqueuer](inj, &fakeVariantEnqueuer{})
	do.OverrideValue[jobs.AdminJobService](inj, newFakeAdminJobService())
	do.OverrideValue(inj, api.NewRateLimiter(10, 50))
	do.Bind[*auth.Service, api.AuthService]()(inj)
	do.Bind[*media.ImageService, api.ImageService]()(inj)
	do.Bind[*media.LibraryService, api.LibraryService]()(inj)
	do.Bind[*media.TagService, api.TagService]()(inj)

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
		ImageRepo: imageRepo,
		TagRepo:   tagRepo,
	}
}

func loginTestUser(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"password": testPassword,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	cookie := findCookie(rec.Result().Cookies(), "tan_session")
	require.NotNil(t, cookie)
	return cookie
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
