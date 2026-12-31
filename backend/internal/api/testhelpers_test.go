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
	"github.com/yasamari/tan/backend/internal/events"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/jobs"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/settings"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

const (
	testPassword     = "test-password"
	testPasswordHash = "$2b$12$JVZ7LQcY8/gSh0sKWFPr5.441z7oqMkmTUOC72T3r0..y8LWe1.Si"
)

type memorySettingsRepo struct {
	rows map[string]db.AppSetting
}

func newMemorySettingsRepo() *memorySettingsRepo {
	return &memorySettingsRepo{rows: make(map[string]db.AppSetting)}
}

func (m *memorySettingsRepo) List(_ context.Context) ([]db.AppSetting, error) {
	out := make([]db.AppSetting, 0, len(m.rows))
	for _, r := range m.rows {
		out = append(out, r)
	}
	return out, nil
}

func (m *memorySettingsRepo) UpsertAndNotify(_ context.Context, key string, value json.RawMessage) (time.Time, error) {
	now := time.Now().UTC()
	m.rows[key] = db.AppSetting{Key: key, Value: append(json.RawMessage(nil), value...), UpdatedAt: now}
	return now, nil
}

func (m *memorySettingsRepo) DeleteAndNotify(_ context.Context, key string) error {
	delete(m.rows, key)
	return nil
}

type testHarness struct {
	Injector        *do.RootScope
	Router          *api.Router
	ImageRepo       *testutil.MemoryImageRepo
	TagRepo         *testutil.MemoryTagRepo
	SavedSearchRepo *testutil.MemorySavedSearchRepo
	TaggerEnqueuer  *fakeTaggerEnqueuer
	SettingsSvc     *settings.Service
	EventHub        *events.Hub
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

type fakeTaggerEnqueuer struct {
	ids []uuid.UUID
}

func (f *fakeTaggerEnqueuer) EnqueueTagImage(_ context.Context, imageID uuid.UUID) error {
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

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	imageRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imageRepo)
	savedSearchRepo := testutil.NewMemorySavedSearchRepo()
	taggerEnqueuer := &fakeTaggerEnqueuer{}
	settingsRepo := newMemorySettingsRepo()
	settingsSvc := settings.NewService(settingsRepo, logger)
	eventHub := events.NewHub(logger)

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
	do.OverrideValue[db.SavedSearchRepository](inj, savedSearchRepo)
	do.OverrideValue[db.Transactor](inj, imageRepo)
	do.OverrideValue[*settings.Service](inj, settingsSvc)
	do.OverrideValue[api.SettingsService](inj, settingsSvc)
	do.OverrideValue[*events.Hub](inj, eventHub)
	do.OverrideValue[api.EmbeddingStatsProvider](inj, tagRepo)
	do.OverrideValue[api.Pinger](inj, fakePinger{})
	do.OverrideValue[media.VariantJobEnqueuer](inj, &fakeVariantEnqueuer{})
	do.OverrideValue[media.TaggerJobEnqueuer](inj, taggerEnqueuer)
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
		Injector:        inj,
		Router:          router,
		ImageRepo:       imageRepo,
		TagRepo:         tagRepo,
		SavedSearchRepo: savedSearchRepo,
		TaggerEnqueuer:  taggerEnqueuer,
		SettingsSvc:     settingsSvc,
		EventHub:        eventHub,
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
