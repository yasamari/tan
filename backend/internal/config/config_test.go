package config

import "testing"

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
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.EnableFrontend {
		t.Errorf("EnableFrontend = true, want false when TAN_STATIC_DIR is empty")
	}
	if !cfg.EnableAPI {
		t.Errorf("EnableAPI = false, want true")
	}
	if !cfg.EnableImageVariantWorker {
		t.Errorf("EnableImageVariantWorker = false, want true")
	}
	if cfg.ImageVariantWorkerConcurrency != 4 {
		t.Errorf("ImageVariantWorkerConcurrency = %d, want 4", cfg.ImageVariantWorkerConcurrency)
	}
	if !cfg.NeedsHTTP() || !cfg.NeedsDB() || !cfg.NeedsStorage() || !cfg.NeedsVips() {
		t.Errorf("expected all Needs* helpers true with API+worker enabled")
	}

	// Setting TAN_STATIC_DIR without explicit TAN_ENABLE_FRONTEND enables frontend by default.
	t.Setenv("TAN_STATIC_DIR", "/var/lib/www")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() with TAN_STATIC_DIR error = %v", err)
	}
	if !cfg.EnableFrontend {
		t.Errorf("EnableFrontend = false, want true when TAN_STATIC_DIR is set")
	}
}

func TestLoadFeatureModes(t *testing.T) {
	t.Run("frontend-only", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_STATIC_DIR", "/srv/www")
		t.Setenv("TAN_ENABLE_FRONTEND", "true")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if !cfg.NeedsHTTP() {
			t.Errorf("NeedsHTTP() = false, want true")
		}
		if cfg.NeedsDB() || cfg.NeedsStorage() || cfg.NeedsVips() {
			t.Errorf("frontend-only mode should not require DB, storage, or libvips")
		}
	})

	t.Run("api-only", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_STATIC_DIR", "/srv/www")
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "true")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.EnableFrontend || !cfg.EnableAPI || cfg.EnableImageVariantWorker {
			t.Errorf("unexpected flags: %+v", cfg)
		}
		if !cfg.NeedsHTTP() || !cfg.NeedsDB() || !cfg.NeedsStorage() || !cfg.NeedsVips() {
			t.Errorf("api-only mode should require HTTP, DB, storage, and libvips")
		}
	})

	t.Run("worker-only", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "true")
		t.Setenv("TAN_IMAGE_VARIANT_WORKER_CONCURRENCY", "8")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.NeedsHTTP() {
			t.Errorf("NeedsHTTP() = true, want false for worker-only")
		}
		if !cfg.NeedsDB() || !cfg.NeedsStorage() || !cfg.NeedsVips() {
			t.Errorf("worker-only mode should require DB, storage, and libvips")
		}
		if cfg.ImageVariantWorkerConcurrency != 8 {
			t.Errorf("ImageVariantWorkerConcurrency = %d, want 8", cfg.ImageVariantWorkerConcurrency)
		}
	})

	t.Run("all-disabled fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "false")
		t.Setenv("TAN_ENABLE_API", "false")
		t.Setenv("TAN_ENABLE_IMAGE_VARIANT_WORKER", "false")

		if _, err := Load(); err == nil {
			t.Fatal("expected error when all features are disabled")
		}
	})

	t.Run("frontend-without-static-dir fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_ENABLE_FRONTEND", "true")

		if _, err := Load(); err == nil {
			t.Fatal("expected error when TAN_ENABLE_FRONTEND=true without TAN_STATIC_DIR")
		}
	})

	t.Run("invalid-worker-concurrency fails", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TAN_IMAGE_VARIANT_WORKER_CONCURRENCY", "0")

		if _, err := Load(); err == nil {
			t.Fatal("expected error when worker concurrency < 1")
		}
	})
}
