package config

import (
	"os"
	"testing"
	"time"

	"github.com/kelseyhightower/envconfig"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// validTestHash is a bcrypt hash for "test-password" generated with mkpasswd.
const validTestHash = "$2b$12$JVZ7LQcY8/gSh0sKWFPr5.441z7oqMkmTUOC72T3r0..y8LWe1.Si"

func clearEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"TAN_LISTEN_ADDR",
		"TAN_DATABASE_URL",
		"TAN_DATABASE_SOCKET",
		"TAN_DATABASE_PORT",
		"TAN_DATABASE_USER",
		"TAN_DATABASE_NAME",
		"TAN_PASSWORD_HASH",
		"TAN_COOKIE_NAME",
		"TAN_COOKIE_SECURE",
		"TAN_SESSION_TTL",
		"TAN_AUTO_MIGRATE",
		"TAN_STATIC_DIR",
		"TAN_STORAGE_DIR",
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
		"TAN_MODEL_CACHE_DIR",
		"TAN_HF_TOKEN",
		"HF_TOKEN",
		"TAN_ONNXRUNTIME_LIB_PATH",
		"TAN_ONNX_EXECUTION_PROVIDER",
		"TAN_ONNX_CUDA_DEVICE_ID",
		"TAN_ONNX_OPENVINO_DEVICE_TYPE",
		"TAN_ONNX_INTRA_OP_THREADS",
		"TAN_ONNX_INTER_OP_THREADS",
		"TAN_ONNX_IDLE_TIMEOUT",
	}
	for _, k := range keys {
		t.Setenv(k, "")
		require.NoError(t, os.Unsetenv(k))
	}
}

func loadWithHash(t *testing.T) Config {
	t.Helper()
	t.Setenv("TAN_PASSWORD_HASH", validTestHash)
	cfg, err := Load()
	require.NoError(t, err)
	return cfg
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)

	_, err := Load()
	require.Error(t, err, "API mode requires TAN_PASSWORD_HASH")

	cfg := loadWithHash(t)
	assert.Equal(t, "127.0.0.1:8080", cfg.HTTP.ListenAddr)
	assert.Equal(t, "", cfg.DB.URL)
	assert.Equal(t, "", cfg.DB.Socket)
	assert.Equal(t, 5432, cfg.DB.Port)
	assert.Equal(t, "tan", cfg.DB.User)
	assert.Equal(t, "tan", cfg.DB.Name)
	assert.Equal(t, validTestHash, cfg.Auth.PasswordHash)
	assert.Equal(t, "tan_session", cfg.Auth.CookieName)
	assert.True(t, cfg.Auth.CookieSecure)
	assert.Equal(t, 720*time.Hour, cfg.Auth.SessionTTL)
	assert.True(t, cfg.DB.AutoMigrate)
	assert.Equal(t, "", cfg.HTTP.StaticDir)
	assert.Equal(t, "./.data/storage", cfg.Storage.Dir)
	assert.Empty(t, cfg.HTTP.TrustedOrigins)
	assert.False(t, cfg.HTTP.TrustProxy)
	assert.False(t, cfg.HTTP.EnableFrontend)
	assert.True(t, cfg.HTTP.EnableAPI)
	assert.True(t, cfg.Worker.EnableImageVariantWorker)
	assert.Equal(t, 4, cfg.Worker.ImageVariantConcurrency)
	assert.True(t, cfg.Worker.EnableTaggerWorker)
	assert.Equal(t, 1, cfg.Worker.TaggerConcurrency)
	assert.True(t, cfg.Worker.EnableVectorIndexWorker)
	assert.Equal(t, 6*time.Hour, cfg.Worker.VectorIndexMaintenanceInterval)
	assert.Equal(t, "./.data/models", cfg.ONNX.ModelCacheDir)
	assert.Equal(t, "", cfg.ONNX.HFToken)
	assert.Equal(t, "", cfg.ONNX.ONNXRuntimeLibPath)
	assert.Equal(t, ExecutionProviderAuto, cfg.ONNX.ExecutionProvider)
	assert.Equal(t, 0, cfg.ONNX.CUDADeviceID)
	assert.Equal(t, "AUTO", cfg.ONNX.OpenVINODeviceType)
	assert.Equal(t, 0, cfg.ONNX.IntraOpThreads)
	assert.Equal(t, 0, cfg.ONNX.InterOpThreads)
	assert.True(t, cfg.HasWorkers())
	assert.True(t, cfg.NeedsHTTP())
	assert.True(t, cfg.NeedsDB())
	assert.True(t, cfg.NeedsStorage())

	// Setting TAN_STATIC_DIR without explicit TAN_ENABLE_FRONTEND enables frontend by default.
	t.Setenv("TAN_STATIC_DIR", "/var/lib/www")
	cfg, err = Load()
	require.NoError(t, err)
	assert.True(t, cfg.HTTP.EnableFrontend)
}

func TestLoadEnvOverrides(t *testing.T) {
	t.Run("hf-token fallback and precedence", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("HF_TOKEN", "  hf_fallback  ")
		cfg := loadWithHash(t)
		assert.Equal(t, "hf_fallback", cfg.ONNX.HFToken)

		t.Setenv("TAN_HF_TOKEN", "   ")
		cfg = loadWithHash(t)
		assert.Equal(t, "hf_fallback", cfg.ONNX.HFToken)

		t.Setenv("TAN_HF_TOKEN", "  tan_primary  ")
		cfg = loadWithHash(t)
		assert.Equal(t, "tan_primary", cfg.ONNX.HFToken)
	})

	t.Run("trusted-origins trimming and empty filtering", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_TRUSTED_ORIGINS", " https://a.example , , https://b.example,")
		cfg := loadWithHash(t)
		assert.Equal(t, []string{"https://a.example", "https://b.example"}, cfg.HTTP.TrustedOrigins)
	})

	t.Run("tagger and runtime env overrides", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ONNXRUNTIME_LIB_PATH", " /usr/lib/libonnxruntime.so ")
		t.Setenv("TAN_ONNX_EXECUTION_PROVIDER", "  CUDA  ")
		t.Setenv("TAN_ONNX_CUDA_DEVICE_ID", "2")
		t.Setenv("TAN_ONNX_OPENVINO_DEVICE_TYPE", " GPU ")
		t.Setenv("TAN_ONNX_INTRA_OP_THREADS", "4")
		t.Setenv("TAN_ONNX_INTER_OP_THREADS", "2")

		cfg := loadWithHash(t)
		assert.Equal(t, "/usr/lib/libonnxruntime.so", cfg.ONNX.ONNXRuntimeLibPath)
		assert.Equal(t, ExecutionProviderCUDA, cfg.ONNX.ExecutionProvider)
		assert.Equal(t, 2, cfg.ONNX.CUDADeviceID)
		assert.Equal(t, "GPU", cfg.ONNX.OpenVINODeviceType)
		assert.Equal(t, 4, cfg.ONNX.IntraOpThreads)
		assert.Equal(t, 2, cfg.ONNX.InterOpThreads)
	})

	t.Run("ignores unprefixed variables except HF_TOKEN", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("LISTEN_ADDR", "0.0.0.0:9999")
		t.Setenv("DATABASE_URL", "postgres://unprefixed")
		cfg := loadWithHash(t)
		assert.Equal(t, "127.0.0.1:8080", cfg.HTTP.ListenAddr)
		assert.Equal(t, "", cfg.DB.URL)
	})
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
		t.Setenv("TAN_ENABLE_TAG_INDEX_SYNC_WORKER", "false")

		cfg, err := Load()
		require.NoError(t, err)
		assert.False(t, cfg.HasWorkers())
		assert.True(t, cfg.NeedsHTTP())
		assert.False(t, cfg.NeedsDB())
		assert.False(t, cfg.NeedsStorage())
	})

	t.Run("api-only", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_PASSWORD_HASH", validTestHash)
		t.Setenv("TAN_STATIC_DIR", "/srv/www")
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "true")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")
		t.Setenv("TAN_ENABLE_TAGGER_WORKER", "false")
		t.Setenv("TAN_ENABLE_VECTOR_INDEX_WORKER", "false")
		t.Setenv("TAN_ENABLE_TAG_INDEX_SYNC_WORKER", "false")

		cfg, err := Load()
		require.NoError(t, err)
		assert.False(t, cfg.HTTP.EnableFrontend)
		assert.True(t, cfg.HTTP.EnableAPI)
		assert.False(t, cfg.HasWorkers())
		assert.True(t, cfg.NeedsHTTP())
		assert.True(t, cfg.NeedsDB())
		assert.True(t, cfg.NeedsStorage())
	})

	t.Run("worker-only needs no auth config", func(t *testing.T) {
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
		assert.Equal(t, 8, cfg.Worker.ImageVariantConcurrency)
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
	})

	t.Run("all-disabled fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")
		t.Setenv("TAN_ENABLE_TAGGER_WORKER", "false")
		t.Setenv("TAN_ENABLE_VECTOR_INDEX_WORKER", "false")
		t.Setenv("TAN_ENABLE_TAG_INDEX_SYNC_WORKER", "false")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("frontend-without-static-dir fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "true")

		_, err := Load()
		require.Error(t, err)
	})
}

func TestLoadValidation(t *testing.T) {
	t.Run("invalid worker concurrency fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_PASSWORD_HASH", validTestHash)
		t.Setenv("TAN_IMAGE_VARIANT_WORKER_CONCURRENCY", "0")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("invalid tagger concurrency fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_PASSWORD_HASH", validTestHash)
		t.Setenv("TAN_TAGGER_WORKER_CONCURRENCY", "0")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("invalid execution provider fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_PASSWORD_HASH", validTestHash)
		t.Setenv("TAN_ONNX_EXECUTION_PROVIDER", "metal")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("invalid vector maintenance interval fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_PASSWORD_HASH", validTestHash)
		t.Setenv("TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL", "0s")

		_, err := Load()
		require.Error(t, err)
	})

	t.Run("invalid database port fails", func(t *testing.T) {
		for _, bad := range []string{"0", "65536", "-1", "abc"} {
			t.Run(bad, func(t *testing.T) {
				clearEnv(t)
				t.Setenv("TAN_PASSWORD_HASH", validTestHash)
				t.Setenv("TAN_DATABASE_PORT", bad)

				_, err := Load()
				var parseErr *envconfig.ParseError
				if bad == "0" || bad == "65536" || bad == "-1" {
					require.Error(t, err)
				} else {
					require.ErrorAs(t, err, &parseErr)
					assert.Equal(t, "TAN_DATABASE_PORT", parseErr.KeyName)
				}
			})
		}
	})

	t.Run("invalid session ttl fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_PASSWORD_HASH", validTestHash)
		t.Setenv("TAN_SESSION_TTL", "-1h")
		_, err := Load()
		require.Error(t, err)
	})

	t.Run("negative tagger device or threads fail", func(t *testing.T) {
		for _, key := range []string{
			"TAN_ONNX_CUDA_DEVICE_ID",
			"TAN_ONNX_INTRA_OP_THREADS",
			"TAN_ONNX_INTER_OP_THREADS",
		} {
			t.Run(key, func(t *testing.T) {
				clearEnv(t)
				t.Setenv("TAN_PASSWORD_HASH", validTestHash)
				t.Setenv(key, "-1")

				_, err := Load()
				require.Error(t, err)
			})
		}
	})

	t.Run("empty required strings fail via cross-field validation", func(t *testing.T) {
		for _, key := range []string{
			"TAN_LISTEN_ADDR",
			"TAN_COOKIE_NAME",
			"TAN_STORAGE_DIR",
			"TAN_MODEL_CACHE_DIR",
		} {
			t.Run(key, func(t *testing.T) {
				clearEnv(t)
				t.Setenv("TAN_PASSWORD_HASH", validTestHash)
				t.Setenv(key, "   ")

				_, err := Load()
				require.Error(t, err)
			})
		}
	})
}
