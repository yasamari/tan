package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func clearEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"TAN_LISTEN_ADDR",
		"TAN_DATABASE_URL",
		"TAN_DATABASE_SOCKET",
		"TAN_DATABASE_PORT",
		"TAN_DATABASE_USER",
		"TAN_DATABASE_NAME",
		"TAN_COOKIE_NAME",
		"TAN_COOKIE_SECURE",
		"TAN_SESSION_TTL",
		"TAN_ALLOW_REGISTRATION",
		"TAN_AUTO_MIGRATE",
		"TAN_STATIC_DIR",
		"TAN_STORAGE_DIR",
		"TAN_MAX_UPLOAD_BYTES",
		"TAN_TRUSTED_ORIGINS",
		"TAN_TRUST_PROXY",
		"TAN_ENABLE_FRONTEND",
		"TAN_ENABLE_API",
		"TAN_ENABLE_IMAGE_VARIANT_WORKER",
		"TAN_IMAGE_VARIANT_WORKER_CONCURRENCY",
	}
	for _, k := range keys {
		t.Setenv(k, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)

	cfg, err := Load()
	require.NoError(t, err)
	assert.False(t, cfg.EnableFrontend)
	assert.True(t, cfg.EnableAPI)
	assert.True(t, cfg.EnableImageVariantWorker)
	assert.Equal(t, 4, cfg.ImageVariantWorkerConcurrency)
	assert.True(t, cfg.NeedsHTTP())
	assert.True(t, cfg.NeedsDB())
	assert.True(t, cfg.NeedsStorage())
	assert.True(t, cfg.NeedsVips())

	// Setting TAN_STATIC_DIR without explicit TAN_ENABLE_FRONTEND enables frontend by default.
	t.Setenv("TAN_STATIC_DIR", "/var/lib/www")
	cfg, err = Load()
	require.NoError(t, err)
	assert.True(t, cfg.EnableFrontend)
}

func TestLoadFeatureModes(t *testing.T) {
	t.Run("frontend-only", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_STATIC_DIR", "/srv/www")
		t.Setenv("TAN_ENABLE_FRONTEND", "true")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")

		cfg, err := Load()
		require.NoError(t, err)
		assert.True(t, cfg.NeedsHTTP())
		assert.False(t, cfg.NeedsDB())
		assert.False(t, cfg.NeedsStorage())
		assert.False(t, cfg.NeedsVips())
	})

	t.Run("api-only", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_STATIC_DIR", "/srv/www")
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "true")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")

		cfg, err := Load()
		require.NoError(t, err)
		assert.False(t, cfg.EnableFrontend)
		assert.True(t, cfg.EnableAPI)
		assert.False(t, cfg.EnableImageVariantWorker)
		assert.True(t, cfg.NeedsHTTP())
		assert.True(t, cfg.NeedsDB())
		assert.True(t, cfg.NeedsStorage())
		assert.True(t, cfg.NeedsVips())
	})

	t.Run("worker-only", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "true")
		t.Setenv("TAN_IMAGE_VARIANT_WORKER_CONCURRENCY", "8")

		cfg, err := Load()
		require.NoError(t, err)
		assert.False(t, cfg.NeedsHTTP())
		assert.True(t, cfg.NeedsDB())
		assert.True(t, cfg.NeedsStorage())
		assert.True(t, cfg.NeedsVips())
		assert.Equal(t, 8, cfg.ImageVariantWorkerConcurrency)
	})

	t.Run("all-disabled fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("frontend-without-static-dir fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "true")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("invalid-worker-concurrency fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_IMAGE_VARIANT_WORKER_CONCURRENCY", "0")

		_, err := Load()
		require.Error(t, err)
	})
}
