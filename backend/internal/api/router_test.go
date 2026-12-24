package api_test

import (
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
	"github.com/yasamari/tan/backend/internal/config"
)

func TestAPI_RateLimitingAndSPAFallback(t *testing.T) {
	staticDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("<!doctype html><title>tan</title>"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(staticDir, "manifest.webmanifest"), []byte(`{"name":"tan"}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(staticDir, "service-worker.js"), []byte("// sw"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(staticDir, "_app", "immutable"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(staticDir, "_app", "immutable", "app.js"), []byte("console.log('tan')"), 0o644))

	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{
			StaticDir:      staticDir,
			EnableAPI:      true,
			EnableFrontend: true,
		},
	}, func(inj do.Injector) {
		do.OverrideValue(inj, api.NewRateLimiter(0.01, 2))
	})
	h := harness.Router.Handler

	// First two login attempts allowed (401 invalid credentials), third hits 429
	for i := range 2 {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
			"password": "wrong-password",
		})
		require.Equal(t, http.StatusUnauthorized, rec.Code, "attempt %d", i+1)
	}
	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"password": "wrong-password",
	})
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("Retry-After"))

	// SPA route fallback serves index.html without stale caching
	spaRec := doJSON(t, h, http.MethodGet, "/settings", nil)
	assert.Equal(t, http.StatusOK, spaRec.Code)
	assert.Contains(t, spaRec.Body.String(), "<title>tan</title>")
	assert.Equal(t, "no-cache", spaRec.Header().Get("Cache-Control"))

	// Immutable asset sets immutable cache header
	assetRec := doJSON(t, h, http.MethodGet, "/_app/immutable/app.js", nil)
	assert.Equal(t, http.StatusOK, assetRec.Code)
	assert.Contains(t, assetRec.Header().Get("Cache-Control"), "immutable")

	// PWA assets disable stale caching and set manifest MIME type
	manifestRec := doJSON(t, h, http.MethodGet, "/manifest.webmanifest", nil)
	assert.Equal(t, http.StatusOK, manifestRec.Code)
	assert.Contains(t, manifestRec.Header().Get("Content-Type"), "application/manifest+json")
	assert.Equal(t, "no-cache", manifestRec.Header().Get("Cache-Control"))

	swRec := doJSON(t, h, http.MethodGet, "/service-worker.js", nil)
	assert.Equal(t, http.StatusOK, swRec.Code)
	assert.Equal(t, "no-cache", swRec.Header().Get("Cache-Control"))
	assert.NotEmpty(t, swRec.Header().Get("ETag"))
	assert.Empty(t, swRec.Header().Get("Last-Modified"))

	// Nix-store files all share mtime=1970-01-01T00:00:01Z; If-Modified-Since must not cause false 304,
	// while matching ETag returns 304 and updated content returns 200 with a new ETag.
	nixEpoch := time.Unix(1, 0).UTC()
	swPath := filepath.Join(staticDir, "service-worker.js")
	require.NoError(t, os.Chtimes(swPath, nixEpoch, nixEpoch))

	imsReq := httptest.NewRequest(http.MethodGet, "/service-worker.js", nil)
	imsReq.Header.Set("If-Modified-Since", nixEpoch.Format(http.TimeFormat))
	imsRec := httptest.NewRecorder()
	h.ServeHTTP(imsRec, imsReq)
	assert.Equal(t, http.StatusOK, imsRec.Code)

	inmReq := httptest.NewRequest(http.MethodGet, "/service-worker.js", nil)
	inmReq.Header.Set("If-None-Match", swRec.Header().Get("ETag"))
	inmRec := httptest.NewRecorder()
	h.ServeHTTP(inmRec, inmReq)
	assert.Equal(t, http.StatusNotModified, inmRec.Code)

	require.NoError(t, os.WriteFile(swPath, []byte("// sw v2"), 0o644))
	require.NoError(t, os.Chtimes(swPath, nixEpoch, nixEpoch))
	swV2Req := httptest.NewRequest(http.MethodGet, "/service-worker.js", nil)
	swV2Req.Header.Set("If-None-Match", swRec.Header().Get("ETag"))
	swV2Rec := httptest.NewRecorder()
	h.ServeHTTP(swV2Rec, swV2Req)
	assert.Equal(t, http.StatusOK, swV2Rec.Code)
	assert.Equal(t, "// sw v2", swV2Rec.Body.String())
	assert.NotEqual(t, swRec.Header().Get("ETag"), swV2Rec.Header().Get("ETag"))

	indexRec := doJSON(t, h, http.MethodGet, "/index.html", nil)
	assert.Equal(t, http.StatusMovedPermanently, indexRec.Code)
	assert.Equal(t, "no-cache", indexRec.Header().Get("Cache-Control"))

	require.NoError(t, os.WriteFile(filepath.Join(staticDir, "_app", "version.json"), []byte(`{"version":"1"}`), 0o644))
	versionRec := doJSON(t, h, http.MethodGet, "/_app/version.json", nil)
	assert.Equal(t, http.StatusOK, versionRec.Code)
	assert.Equal(t, "no-cache", versionRec.Header().Get("Cache-Control"))

	// Unknown /api/* route returns 404 JSON instead of SPA HTML
	api404 := doJSON(t, h, http.MethodGet, "/api/v1/does-not-exist", nil)
	assert.Equal(t, http.StatusNotFound, api404.Code)
	assert.Contains(t, api404.Header().Get("Content-Type"), "problem+json")
}

func TestAPI_OpenAPISchemaWithoutServices(t *testing.T) {
	cfg := config.Config{
		HTTP: config.HTTPConfig{
			ListenAddr: "127.0.0.1:8080",
			EnableAPI:  true,
		},
		Storage: config.StorageConfig{
			Dir: "./.data/storage",
		},
		Auth: config.AuthConfig{
			CookieName: "tan_session",
		},
	}
	router, err := api.NewSchemaRouter(cfg)
	require.NoError(t, err)
	require.NotNil(t, router.API)

	yamlBytes, err := router.API.OpenAPI().DowngradeYAML()
	require.NoError(t, err)
	assert.Contains(t, string(yamlBytes), "openapi: 3.0.3")
}

func TestAPI_FeatureModes(t *testing.T) {
	staticDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("<!doctype html><title>tan-frontend-only</title>"), 0o644))

	t.Run("frontend-only serves SPA and 404s API", func(t *testing.T) {
		harness := setupTestRouter(t, config.Config{
			HTTP: config.HTTPConfig{
				StaticDir:      staticDir,
				EnableFrontend: true,
				EnableAPI:      false,
			},
		})
		require.Nil(t, harness.Router.API)
		h := harness.Router.Handler

		spaRec := doJSON(t, h, http.MethodGet, "/admin/jobs", nil)
		assert.Equal(t, http.StatusOK, spaRec.Code)
		assert.Contains(t, spaRec.Body.String(), "tan-frontend-only")

		apiRec := doJSON(t, h, http.MethodGet, "/api/v1/health", nil)
		assert.Equal(t, http.StatusNotFound, apiRec.Code)
	})

	t.Run("api-only serves API and omits SPA", func(t *testing.T) {
		harness := setupTestRouter(t, config.Config{
			HTTP: config.HTTPConfig{
				StaticDir:      staticDir,
				EnableFrontend: false,
				EnableAPI:      true,
			},
		})
		require.NotNil(t, harness.Router.API)
		h := harness.Router.Handler

		healthRec := doJSON(t, h, http.MethodGet, "/api/v1/health", nil)
		assert.Equal(t, http.StatusOK, healthRec.Code)

		rootRec := doJSON(t, h, http.MethodGet, "/", nil)
		assert.Equal(t, http.StatusNotFound, rootRec.Code)
	})
}
