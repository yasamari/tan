package config

import (
	"testing"
	"time"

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
		"TAN_ENABLE_TAGGER_WORKER",
		"TAN_TAGGER_WORKER_CONCURRENCY",
		"TAN_ENABLE_VECTOR_INDEX_WORKER",
		"TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL",
		"TAN_TAGGER_MODEL_ID",
		"TAN_TAGGER_MODEL_REVISION",
		"TAN_TAGGER_MODEL_DIR",
		"TAN_MODEL_CACHE_DIR",
		"TAN_HF_TOKEN",
		"HF_TOKEN",
		"TAN_ONNXRUNTIME_LIB_PATH",
		"TAN_TAGGER_EXECUTION_PROVIDER",
		"TAN_TAGGER_CUDA_DEVICE_ID",
		"TAN_TAGGER_OPENVINO_DEVICE_TYPE",
		"TAN_TAGGER_INTRA_OP_THREADS",
		"TAN_TAGGER_INTER_OP_THREADS",
		"TAN_TAGGER_THRESHOLD_GENERAL",
		"TAN_TAGGER_THRESHOLD_CHARACTER",
		"TAN_TAGGER_THRESHOLD_COPYRIGHT",
		"TAN_TAGGER_THRESHOLD_STYLE",
		"TAN_TAGGER_THRESHOLD_META",
		"TAN_TAGGER_THRESHOLD_RATING",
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
	assert.True(t, cfg.EnableTaggerWorker)
	assert.Equal(t, 1, cfg.TaggerWorkerConcurrency)
	assert.True(t, cfg.EnableVectorIndexWorker)
	assert.Equal(t, 6*time.Hour, cfg.VectorIndexMaintenanceInterval)
	assert.Equal(t, DefaultTaggerModelID, cfg.TaggerModelID)
	assert.Equal(t, "main", cfg.TaggerModelRevision)
	assert.Equal(t, ExecutionProviderAuto, cfg.TaggerExecutionProvider)
	assert.Equal(t, "AUTO", cfg.TaggerOpenVINODeviceType)
	assert.True(t, cfg.HasWorkers())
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
		t.Setenv("TAN_ENABLE_TAGGER_WORKER", "false")
		t.Setenv("TAN_ENABLE_VECTOR_INDEX_WORKER", "false")

		cfg, err := Load()
		require.NoError(t, err)
		assert.False(t, cfg.HasWorkers())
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
		t.Setenv("TAN_ENABLE_TAGGER_WORKER", "false")
		t.Setenv("TAN_ENABLE_VECTOR_INDEX_WORKER", "false")

		cfg, err := Load()
		require.NoError(t, err)
		assert.False(t, cfg.EnableFrontend)
		assert.True(t, cfg.EnableAPI)
		assert.False(t, cfg.HasWorkers())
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
		t.Setenv("TAN_ENABLE_TAGGER_WORKER", "false")
		t.Setenv("TAN_ENABLE_VECTOR_INDEX_WORKER", "false")

		cfg, err := Load()
		require.NoError(t, err)
		assert.True(t, cfg.HasWorkers())
		assert.False(t, cfg.NeedsHTTP())
		assert.True(t, cfg.NeedsDB())
		assert.True(t, cfg.NeedsStorage())
		assert.True(t, cfg.NeedsVips())
		assert.Equal(t, 8, cfg.ImageVariantWorkerConcurrency)
	})

	t.Run("vector-index-worker-only", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")
		t.Setenv("TAN_ENABLE_TAGGER_WORKER", "false")
		t.Setenv("TAN_ENABLE_VECTOR_INDEX_WORKER", "true")

		cfg, err := Load()
		require.NoError(t, err)
		assert.True(t, cfg.HasWorkers())
		assert.False(t, cfg.NeedsHTTP())
		assert.True(t, cfg.NeedsDB())
		assert.False(t, cfg.NeedsStorage())
		assert.False(t, cfg.NeedsVips())
	})

	t.Run("tagger-worker-only", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")
		t.Setenv("TAN_ENABLE_TAGGER_WORKER", "true")
		t.Setenv("TAN_ENABLE_VECTOR_INDEX_WORKER", "false")

		cfg, err := Load()
		require.NoError(t, err)
		assert.True(t, cfg.HasWorkers())
		assert.False(t, cfg.NeedsHTTP())
		assert.True(t, cfg.NeedsDB())
		assert.True(t, cfg.NeedsStorage())
		assert.False(t, cfg.NeedsVips())
	})

	t.Run("all-disabled fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")
		t.Setenv("TAN_ENABLE_TAGGER_WORKER", "false")
		t.Setenv("TAN_ENABLE_VECTOR_INDEX_WORKER", "false")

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

	t.Run("invalid-tagger-concurrency fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_TAGGER_WORKER_CONCURRENCY", "0")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("invalid-execution-provider fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_TAGGER_EXECUTION_PROVIDER", "metal")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("invalid-threshold fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_TAGGER_THRESHOLD_GENERAL", "1.2")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("invalid-vector-maintenance-interval fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL", "0s")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("tagger-threshold-overrides", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_TAGGER_THRESHOLD_GENERAL", "0.25")
		t.Setenv("TAN_TAGGER_THRESHOLD_CHARACTER", "0.5")

		cfg, err := Load()
		require.NoError(t, err)
		require.NotNil(t, cfg.TaggerThresholdGeneral)
		require.NotNil(t, cfg.TaggerThresholdCharacter)
		assert.InDelta(t, 0.25, *cfg.TaggerThresholdGeneral, 1e-9)
		assert.InDelta(t, 0.5, *cfg.TaggerThresholdCharacter, 1e-9)
		assert.Nil(t, cfg.TaggerThresholdStyle)
	})
}
