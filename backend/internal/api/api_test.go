package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cshum/vipsgen/v2/vips"
	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/storage"
)

type memoryRepo struct {
	mu       sync.Mutex
	users    map[uuid.UUID]*db.User
	sessions map[uuid.UUID]*db.Session
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{
		users:    make(map[uuid.UUID]*db.User),
		sessions: make(map[uuid.UUID]*db.Session),
	}
}

func (m *memoryRepo) Ping(_ context.Context) error { return nil }

func (m *memoryRepo) CountUsers(_ context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return int64(len(m.users)), nil
}

func (m *memoryRepo) CreateUserWithBootstrap(_ context.Context, username, passwordHash string, allowRegistration bool) (*db.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if strings.EqualFold(u.Username, username) {
			return nil, db.ErrUsernameTaken
		}
	}
	role := db.RoleUser
	if len(m.users) == 0 {
		role = db.RoleAdmin
	} else if !allowRegistration {
		return nil, db.ErrRegistrationDisabled
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	u := &db.User{
		ID:           id,
		Username:     username,
		PasswordHash: passwordHash,
		Role:         role,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	m.users[id] = u
	cp := *u
	return &cp, nil
}

func (m *memoryRepo) GetUserByUsername(_ context.Context, username string) (*db.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if strings.EqualFold(u.Username, username) {
			cp := *u
			return &cp, nil
		}
	}
	return nil, db.ErrNotFound
}

func (m *memoryRepo) GetUserByID(_ context.Context, id uuid.UUID) (*db.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (m *memoryRepo) UpdateUserPassword(_ context.Context, userID uuid.UUID, newPasswordHash string, currentSessionID uuid.UUID, newTokenHash []byte, revokeOthers bool) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return 0, db.ErrNotFound
	}
	u.PasswordHash = newPasswordHash
	if s, ok := m.sessions[currentSessionID]; ok && s.UserID == userID {
		s.TokenHash = append([]byte(nil), newTokenHash...)
		s.LastUsedAt = time.Now().UTC()
	} else {
		return 0, db.ErrNotFound
	}
	var revoked int64
	if revokeOthers {
		for id, s := range m.sessions {
			if s.UserID == userID && id != currentSessionID {
				delete(m.sessions, id)
				revoked++
			}
		}
	}
	return revoked, nil
}

func (m *memoryRepo) CreateSession(_ context.Context, session *db.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *session
	cp.TokenHash = append([]byte(nil), session.TokenHash...)
	m.sessions[session.ID] = &cp
	return nil
}

func (m *memoryRepo) GetSessionWithUserByTokenHash(_ context.Context, tokenHash []byte) (*db.Session, *db.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for _, s := range m.sessions {
		if bytes.Equal(s.TokenHash, tokenHash) && s.ExpiresAt.After(now) {
			u := m.users[s.UserID]
			if u == nil {
				return nil, nil, db.ErrNotFound
			}
			sc := *s
			uc := *u
			return &sc, &uc, nil
		}
	}
	return nil, nil, db.ErrNotFound
}

func (m *memoryRepo) TouchSession(_ context.Context, sessionID uuid.UUID, lastUsedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[sessionID]; ok {
		s.LastUsedAt = lastUsedAt
	}
	return nil
}

func (m *memoryRepo) ListUserSessions(_ context.Context, userID uuid.UUID) ([]db.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	var out []db.Session
	for _, s := range m.sessions {
		if s.UserID == userID && s.ExpiresAt.After(now) {
			out = append(out, *s)
		}
	}
	return out, nil
}

func (m *memoryRepo) DeleteSession(_ context.Context, sessionID, userID uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok || s.UserID != userID {
		return false, nil
	}
	delete(m.sessions, sessionID)
	return true, nil
}

func (m *memoryRepo) DeleteOtherSessions(_ context.Context, userID, keepSessionID uuid.UUID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for id, s := range m.sessions {
		if s.UserID == userID && id != keepSessionID {
			delete(m.sessions, id)
			count++
		}
	}
	return count, nil
}

func (m *memoryRepo) DeleteExpiredSessions(_ context.Context) (int64, error) {
	return 0, nil
}

func setupTestServer(t *testing.T, staticDir string, limiter *api.RateLimiter) http.Handler {
	t.Helper()
	hasher, err := auth.NewPasswordHasher()
	if err != nil {
		t.Fatalf("NewPasswordHasher() error = %v", err)
	}
	repo := newMemoryRepo()
	svc := auth.NewService(repo, hasher, 24*time.Hour, true)
	cfg := config.Config{
		ListenAddr:        "127.0.0.1:8080",
		CookieName:        "tan_session",
		CookieSecure:      false,
		SessionTTL:        24 * time.Hour,
		AllowRegistration: true,
		StaticDir:         staticDir,
	}
	handler, _, err := api.NewRouter(cfg, svc, repo, api.RouterOptions{
		AuthRateLimiter: limiter,
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}
	return handler
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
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

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestAPI_EndToEndAuthAndSecurity(t *testing.T) {
	h := setupTestServer(t, "", api.NewRateLimiter(10, 50))

	// Unauthenticated /me returns 401
	rec := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /auth/me unauth status = %d, want 401", rec.Code)
	}

	// Register admin user
	rec = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "admin_user",
		"password": "super-secret-password",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /auth/register status = %d, body = %s", rec.Code, rec.Body.String())
	}

	cookie1 := findCookie(rec.Result().Cookies(), "tan_session")
	if cookie1 == nil || !cookie1.HttpOnly || cookie1.SameSite != http.SameSiteLaxMode || cookie1.Value == "" {
		t.Fatalf("unexpected session cookie: %+v", cookie1)
	}

	// Cross-site POST blocked by CrossOriginProtection
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	csrfReq.Header.Set("Sec-Fetch-Site", "cross-site")
	csrfReq.AddCookie(cookie1)
	csrfRec := httptest.NewRecorder()
	h.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("cross-site POST status = %d, want 403", csrfRec.Code)
	}

	// Authenticated /me succeeds
	rec = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, cookie1)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /auth/me status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Login second session
	rec = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "admin_user",
		"password": "super-secret-password",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /auth/login status = %d, body = %s", rec.Code, rec.Body.String())
	}
	cookie2 := findCookie(rec.Result().Cookies(), "tan_session")
	if cookie2 == nil || cookie2.Value == cookie1.Value {
		t.Fatalf("expected distinct second session cookie")
	}

	// List sessions returns 2 active sessions
	rec = doJSON(t, h, http.MethodGet, "/api/v1/auth/sessions", nil, cookie2)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /auth/sessions status = %d", rec.Code)
	}
	var listResp struct {
		Sessions []api.SessionResponse `json:"sessions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	if len(listResp.Sessions) != 2 {
		t.Fatalf("len(sessions) = %d, want 2", len(listResp.Sessions))
	}

	// Change password rotates cookie2 and revokes cookie1
	rec = doJSON(t, h, http.MethodPut, "/api/v1/auth/password", map[string]any{
		"current_password":      "super-secret-password",
		"new_password":          "rotated-secret-password",
		"revoke_other_sessions": true,
	}, cookie2)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /auth/password status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rotatedCookie := findCookie(rec.Result().Cookies(), "tan_session")
	if rotatedCookie == nil || rotatedCookie.Value == cookie2.Value {
		t.Fatalf("expected rotated cookie on password change")
	}

	// cookie1 must now be unauthorized
	rec = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, cookie1)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("cookie1 after password change status = %d, want 401", rec.Code)
	}

	// Logout clears cookie and revokes session
	rec = doJSON(t, h, http.MethodPost, "/api/v1/auth/logout", nil, rotatedCookie)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST /auth/logout status = %d, body = %s", rec.Code, rec.Body.String())
	}
	cleared := findCookie(rec.Result().Cookies(), "tan_session")
	if cleared == nil || cleared.MaxAge != -1 {
		t.Fatalf("expected cleared MaxAge=-1 cookie, got %+v", cleared)
	}
	rec = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, rotatedCookie)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("rotatedCookie after logout status = %d, want 401", rec.Code)
	}
}

func TestAPI_RateLimitingAndSPAFallback(t *testing.T) {
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("<!doctype html><title>tan</title>"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(staticDir, "_app", "immutable"), 0o755); err != nil {
		t.Fatalf("mkdir immutable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "_app", "immutable", "app.js"), []byte("console.log('tan')"), 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}

	h := setupTestServer(t, staticDir, api.NewRateLimiter(0.01, 2))

	// First two login attempts allowed (401 invalid credentials), third hits 429
	for i := range 2 {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
			"username": "nobody",
			"password": "wrong-password",
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i+1, rec.Code)
		}
	}
	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "nobody",
		"password": "wrong-password",
	})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd attempt status = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429")
	}

	// SPA route fallback serves index.html
	spaRec := doJSON(t, h, http.MethodGet, "/settings", nil)
	if spaRec.Code != http.StatusOK || !strings.Contains(spaRec.Body.String(), "<title>tan</title>") {
		t.Fatalf("SPA fallback status=%d body=%q", spaRec.Code, spaRec.Body.String())
	}

	// Immutable asset sets immutable cache header
	assetRec := doJSON(t, h, http.MethodGet, "/_app/immutable/app.js", nil)
	if assetRec.Code != http.StatusOK || !strings.Contains(assetRec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset status=%d cache=%q", assetRec.Code, assetRec.Header().Get("Cache-Control"))
	}

	// Unknown /api/* route returns 404 JSON instead of SPA HTML
	api404 := doJSON(t, h, http.MethodGet, "/api/v1/does-not-exist", nil)
	if api404.Code != http.StatusNotFound || !strings.Contains(api404.Header().Get("Content-Type"), "problem+json") {
		t.Fatalf("missing API route status=%d ct=%q", api404.Code, api404.Header().Get("Content-Type"))
	}
}

func TestAPI_OpenAPIDowngradeNoDB(t *testing.T) {
	cfg := config.Config{
		ListenAddr:     "127.0.0.1:8080",
		CookieName:     "tan_session",
		SessionTTL:     24 * time.Hour,
		StorageDir:     "./.data/storage",
		MaxUploadBytes: 50 * 1024 * 1024,
	}
	_, humaAPI, err := api.NewRouter(cfg, nil, nil)
	if err != nil {
		t.Fatalf("NewRouter(nil, nil) error = %v", err)
	}
	yamlBytes, err := humaAPI.OpenAPI().DowngradeYAML()
	if err != nil {
		t.Fatalf("DowngradeYAML() error = %v", err)
	}
	if !bytes.Contains(yamlBytes, []byte("openapi: 3.0.3")) {
		t.Fatalf("expected openapi 3.0.3 output, got:\n%s", string(yamlBytes[:min(len(yamlBytes), 400)]))
	}
	_ = errors.New("")
}

type memoryImageRepo struct {
	mu     sync.Mutex
	images []*db.Image
}

func (m *memoryImageRepo) CreateImage(_ context.Context, img *db.Image) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *img
	m.images = append(m.images, &cp)
	return nil
}

func doMultipartUpload(t *testing.T, h http.Handler, filename string, payload []byte, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(payload); err != nil {
		t.Fatalf("part.Write: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("writer.Close: %v", err)
	}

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

func TestAPI_UploadImage(t *testing.T) {
	hasher, err := auth.NewPasswordHasher()
	if err != nil {
		t.Fatalf("NewPasswordHasher: %v", err)
	}
	authRepo := newMemoryRepo()
	authSvc := auth.NewService(authRepo, hasher, 24*time.Hour, true)

	storeDir := t.TempDir()
	store, err := storage.NewLocalStorage(storeDir)
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	imgRepo := &memoryImageRepo{}
	const maxBytes = 1024
	mediaSvc := media.NewService(imgRepo, store, maxBytes)

	cfg := config.Config{
		ListenAddr:        "127.0.0.1:8080",
		CookieName:        "tan_session",
		CookieSecure:      false,
		SessionTTL:        24 * time.Hour,
		AllowRegistration: true,
		StorageDir:        storeDir,
		MaxUploadBytes:    maxBytes,
	}
	h, _, err := api.NewRouter(cfg, authSvc, authRepo, api.RouterOptions{
		AuthRateLimiter: api.NewRateLimiter(10, 50),
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		MediaService:    mediaSvc,
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	rawPNG, err := vips.NewBlack(2, 3, &vips.BlackOptions{Bands: 3})
	if err != nil {
		t.Fatalf("vips.NewBlack: %v", err)
	}
	defer rawPNG.Close()
	imgPNG, err := rawPNG.Copy(&vips.CopyOptions{Interpretation: vips.InterpretationSrgb})
	if err != nil {
		t.Fatalf("vips.Copy: %v", err)
	}
	defer imgPNG.Close()
	pngBytes, err := imgPNG.PngsaveBuffer(nil)
	if err != nil {
		t.Fatalf("PngsaveBuffer: %v", err)
	}

	// Unauthenticated upload returns 401
	unauthRec := doMultipartUpload(t, h, "sample.png", pngBytes)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated upload status = %d, want 401", unauthRec.Code)
	}

	// Register and capture session cookie
	regRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "uploader",
		"password": "super-secret-password",
	})
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register status = %d, body = %s", regRec.Code, regRec.Body.String())
	}
	cookie := findCookie(regRec.Result().Cookies(), "tan_session")

	// Valid PNG upload succeeds with 201 and writes file on disk
	okRec := doMultipartUpload(t, h, "sample.png", pngBytes, cookie)
	if okRec.Code != http.StatusCreated {
		t.Fatalf("valid upload status = %d, body = %s", okRec.Code, okRec.Body.String())
	}
	var resp api.ImageResponse
	if err := json.Unmarshal(okRec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode ImageResponse: %v", err)
	}
	if resp.MimeType != "image/png" || resp.Width == nil || *resp.Width != 2 || resp.Height == nil || *resp.Height != 3 {
		t.Fatalf("unexpected ImageResponse: %+v", resp)
	}
	if len(imgRepo.images) != 1 {
		t.Fatalf("len(images) = %d, want 1", len(imgRepo.images))
	}
	diskPath, err := store.ResolvePath(imgRepo.images[0].StoragePath)
	if err != nil {
		t.Fatalf("ResolvePath: %v", err)
	}
	diskData, err := os.ReadFile(diskPath)
	if err != nil || !bytes.Equal(diskData, pngBytes) {
		t.Fatalf("disk file mismatch err=%v", err)
	}

	// Corrupted image payload with valid PNG header returns 422
	corruptRec := doMultipartUpload(t, h, "corrupt.png", []byte("\x89PNG\r\n\x1a\ncorrupted-payload"), cookie)
	if corruptRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("corrupt png upload status = %d, want 422", corruptRec.Code)
	}

	// Unsupported media type returns 415
	badTypeRec := doMultipartUpload(t, h, "fake.png", []byte("<html>not an image</html>"), cookie)
	if badTypeRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-image upload status = %d, want 415", badTypeRec.Code)
	}

	// Oversized file returns 413
	oversized := append(bytes.Clone(pngBytes), make([]byte, maxBytes)...)
	tooLargeRec := doMultipartUpload(t, h, "huge.png", oversized, cookie)
	if tooLargeRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload status = %d, want 413", tooLargeRec.Code)
	}
}
