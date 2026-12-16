package config

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"
)

const (
	ExecutionProviderAuto     = "auto"
	ExecutionProviderCUDA     = "cuda"
	ExecutionProviderOpenVINO = "openvino"
	ExecutionProviderCPU      = "cpu"

	DefaultTaggerModelID = "yasamari/pixai-tagger-v1.0-onnx"
)

// Config holds application runtime configuration loaded from environment variables.
type Config struct {
	ListenAddr        string
	DatabaseURL       string
	DatabaseSocket    string
	DatabasePort      int
	DatabaseUser      string
	DatabaseName      string
	CookieName        string
	CookieSecure      bool
	SessionTTL        time.Duration
	AllowRegistration bool
	AutoMigrate       bool
	StaticDir         string
	StorageDir        string
	MaxUploadBytes    int64
	TrustedOrigins    []string
	TrustProxy        bool

	EnableFrontend                 bool
	EnableAPI                      bool
	EnableImageVariantWorker       bool
	ImageVariantWorkerConcurrency  int
	EnableTaggerWorker             bool
	TaggerWorkerConcurrency        int
	EnableVectorIndexWorker        bool
	VectorIndexMaintenanceInterval time.Duration

	TaggerModelID            string
	TaggerModelRevision      string
	TaggerModelDir           string
	ModelCacheDir            string
	HFToken                  string
	ONNXRuntimeLibPath       string
	TaggerExecutionProvider  string
	TaggerCUDADeviceID       int
	TaggerOpenVINODeviceType string
	TaggerIntraOpThreads     int
	TaggerInterOpThreads     int

	TaggerThresholdGeneral   *float64
	TaggerThresholdCharacter *float64
	TaggerThresholdCopyright *float64
	TaggerThresholdStyle     *float64
	TaggerThresholdMeta      *float64
	TaggerThresholdRating    *float64
}

// HasWorkers reports whether any River background worker queue is enabled on this instance.
func (c Config) HasWorkers() bool {
	return c.EnableImageVariantWorker || c.EnableTaggerWorker || c.EnableVectorIndexWorker
}

// NeedsHTTP reports whether this instance runs an HTTP listener.
func (c Config) NeedsHTTP() bool {
	return c.EnableFrontend || c.EnableAPI
}

// NeedsDB reports whether this instance requires a PostgreSQL connection.
func (c Config) NeedsDB() bool {
	return c.EnableAPI || c.HasWorkers()
}

// NeedsStorage reports whether this instance accesses image storage on disk.
func (c Config) NeedsStorage() bool {
	return c.EnableAPI || c.EnableImageVariantWorker || c.EnableTaggerWorker
}

// NeedsVips reports whether this instance initializes libvips for image inspection or processing.
func (c Config) NeedsVips() bool {
	return c.EnableAPI || c.EnableImageVariantWorker || c.EnableTaggerWorker
}

// Load reads configuration from environment variables and applies defaults.
func Load() (Config, error) {
	staticDir := strings.TrimSpace(os.Getenv("TAN_STATIC_DIR"))
	hfToken := strings.TrimSpace(os.Getenv("TAN_HF_TOKEN"))
	if hfToken == "" {
		hfToken = strings.TrimSpace(os.Getenv("HF_TOKEN"))
	}

	cfg := Config{
		ListenAddr:                     envString("TAN_LISTEN_ADDR", "127.0.0.1:8080"),
		DatabaseURL:                    strings.TrimSpace(os.Getenv("TAN_DATABASE_URL")),
		DatabaseSocket:                 strings.TrimSpace(os.Getenv("TAN_DATABASE_SOCKET")),
		DatabasePort:                   5432,
		DatabaseUser:                   envString("TAN_DATABASE_USER", "tan"),
		DatabaseName:                   envString("TAN_DATABASE_NAME", "tan"),
		CookieName:                     envString("TAN_COOKIE_NAME", "tan_session"),
		CookieSecure:                   true,
		SessionTTL:                     720 * time.Hour,
		AllowRegistration:              true,
		AutoMigrate:                    true,
		StaticDir:                      staticDir,
		StorageDir:                     envString("TAN_STORAGE_DIR", "./.data/storage"),
		MaxUploadBytes:                 50 * 1024 * 1024,
		TrustProxy:                     false,
		EnableFrontend:                 staticDir != "",
		EnableAPI:                      true,
		EnableImageVariantWorker:       true,
		ImageVariantWorkerConcurrency:  4,
		EnableTaggerWorker:             true,
		TaggerWorkerConcurrency:        1,
		EnableVectorIndexWorker:        true,
		VectorIndexMaintenanceInterval: 6 * time.Hour,
		TaggerModelID:                  envString("TAN_TAGGER_MODEL_ID", DefaultTaggerModelID),
		TaggerModelRevision:            envString("TAN_TAGGER_MODEL_REVISION", "main"),
		TaggerModelDir:                 strings.TrimSpace(os.Getenv("TAN_TAGGER_MODEL_DIR")),
		ModelCacheDir:                  envString("TAN_MODEL_CACHE_DIR", "./.data/models"),
		HFToken:                        hfToken,
		ONNXRuntimeLibPath:             strings.TrimSpace(os.Getenv("TAN_ONNXRUNTIME_LIB_PATH")),
		TaggerExecutionProvider:        strings.ToLower(envString("TAN_TAGGER_EXECUTION_PROVIDER", ExecutionProviderAuto)),
		TaggerCUDADeviceID:             0,
		TaggerOpenVINODeviceType:       envString("TAN_TAGGER_OPENVINO_DEVICE_TYPE", "AUTO"),
		TaggerIntraOpThreads:           0,
		TaggerInterOpThreads:           0,
	}

	var err error
	if cfg.EnableFrontend, err = envBool("TAN_ENABLE_FRONTEND", cfg.EnableFrontend); err != nil {
		return Config{}, err
	}
	if cfg.EnableAPI, err = envBool("TAN_ENABLE_API", cfg.EnableAPI); err != nil {
		return Config{}, err
	}
	if cfg.EnableImageVariantWorker, err = envBool("TAN_ENABLE_IMAGE_VARIANT_WORKER", cfg.EnableImageVariantWorker); err != nil {
		return Config{}, err
	}
	if cfg.ImageVariantWorkerConcurrency, err = envInt("TAN_IMAGE_VARIANT_WORKER_CONCURRENCY", cfg.ImageVariantWorkerConcurrency); err != nil {
		return Config{}, err
	}
	if cfg.EnableTaggerWorker, err = envBool("TAN_ENABLE_TAGGER_WORKER", cfg.EnableTaggerWorker); err != nil {
		return Config{}, err
	}
	if cfg.TaggerWorkerConcurrency, err = envInt("TAN_TAGGER_WORKER_CONCURRENCY", cfg.TaggerWorkerConcurrency); err != nil {
		return Config{}, err
	}
	if cfg.EnableVectorIndexWorker, err = envBool("TAN_ENABLE_VECTOR_INDEX_WORKER", cfg.EnableVectorIndexWorker); err != nil {
		return Config{}, err
	}
	if cfg.VectorIndexMaintenanceInterval, err = envDuration("TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL", cfg.VectorIndexMaintenanceInterval); err != nil {
		return Config{}, err
	}
	if cfg.TaggerCUDADeviceID, err = envInt("TAN_TAGGER_CUDA_DEVICE_ID", cfg.TaggerCUDADeviceID); err != nil {
		return Config{}, err
	}
	if cfg.TaggerIntraOpThreads, err = envInt("TAN_TAGGER_INTRA_OP_THREADS", cfg.TaggerIntraOpThreads); err != nil {
		return Config{}, err
	}
	if cfg.TaggerInterOpThreads, err = envInt("TAN_TAGGER_INTER_OP_THREADS", cfg.TaggerInterOpThreads); err != nil {
		return Config{}, err
	}
	if cfg.TaggerThresholdGeneral, err = envOptionalFloat64("TAN_TAGGER_THRESHOLD_GENERAL"); err != nil {
		return Config{}, err
	}
	if cfg.TaggerThresholdCharacter, err = envOptionalFloat64("TAN_TAGGER_THRESHOLD_CHARACTER"); err != nil {
		return Config{}, err
	}
	if cfg.TaggerThresholdCopyright, err = envOptionalFloat64("TAN_TAGGER_THRESHOLD_COPYRIGHT"); err != nil {
		return Config{}, err
	}
	if cfg.TaggerThresholdStyle, err = envOptionalFloat64("TAN_TAGGER_THRESHOLD_STYLE"); err != nil {
		return Config{}, err
	}
	if cfg.TaggerThresholdMeta, err = envOptionalFloat64("TAN_TAGGER_THRESHOLD_META"); err != nil {
		return Config{}, err
	}
	if cfg.TaggerThresholdRating, err = envOptionalFloat64("TAN_TAGGER_THRESHOLD_RATING"); err != nil {
		return Config{}, err
	}
	if cfg.MaxUploadBytes, err = envInt64("TAN_MAX_UPLOAD_BYTES", cfg.MaxUploadBytes); err != nil {
		return Config{}, err
	}
	if cfg.DatabasePort, err = envInt("TAN_DATABASE_PORT", cfg.DatabasePort); err != nil {
		return Config{}, err
	}
	if cfg.CookieSecure, err = envBool("TAN_COOKIE_SECURE", cfg.CookieSecure); err != nil {
		return Config{}, err
	}
	if cfg.SessionTTL, err = envDuration("TAN_SESSION_TTL", cfg.SessionTTL); err != nil {
		return Config{}, err
	}
	if cfg.AllowRegistration, err = envBool("TAN_ALLOW_REGISTRATION", cfg.AllowRegistration); err != nil {
		return Config{}, err
	}
	if cfg.AutoMigrate, err = envBool("TAN_AUTO_MIGRATE", cfg.AutoMigrate); err != nil {
		return Config{}, err
	}
	if cfg.TrustProxy, err = envBool("TAN_TRUST_PROXY", cfg.TrustProxy); err != nil {
		return Config{}, err
	}

	if rawOrigins := strings.TrimSpace(os.Getenv("TAN_TRUSTED_ORIGINS")); rawOrigins != "" {
		for part := range strings.SplitSeq(rawOrigins, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				cfg.TrustedOrigins = append(cfg.TrustedOrigins, trimmed)
			}
		}
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks invariants across configuration fields.
func (c Config) Validate() error {
	if !c.EnableFrontend && !c.EnableAPI && !c.HasWorkers() {
		return errors.New("at least one feature must be enabled (TAN_ENABLE_FRONTEND, TAN_ENABLE_API, TAN_ENABLE_IMAGE_VARIANT_WORKER, TAN_ENABLE_TAGGER_WORKER, or TAN_ENABLE_VECTOR_INDEX_WORKER)")
	}
	if c.EnableFrontend && strings.TrimSpace(c.StaticDir) == "" {
		return errors.New("TAN_STATIC_DIR must be set when TAN_ENABLE_FRONTEND is true")
	}
	if c.NeedsHTTP() && strings.TrimSpace(c.ListenAddr) == "" {
		return errors.New("TAN_LISTEN_ADDR must not be empty")
	}
	if c.EnableAPI {
		if strings.TrimSpace(c.CookieName) == "" {
			return errors.New("TAN_COOKIE_NAME must not be empty")
		}
		if c.SessionTTL <= 0 {
			return errors.New("TAN_SESSION_TTL must be positive")
		}
	}
	if c.NeedsStorage() {
		if strings.TrimSpace(c.StorageDir) == "" {
			return errors.New("TAN_STORAGE_DIR must not be empty")
		}
		if c.MaxUploadBytes <= 0 {
			return errors.New("TAN_MAX_UPLOAD_BYTES must be positive")
		}
	}
	if c.EnableImageVariantWorker && c.ImageVariantWorkerConcurrency < 1 {
		return errors.New("TAN_IMAGE_VARIANT_WORKER_CONCURRENCY must be at least 1")
	}
	if c.EnableTaggerWorker {
		if c.TaggerWorkerConcurrency < 1 {
			return errors.New("TAN_TAGGER_WORKER_CONCURRENCY must be at least 1")
		}
		if strings.TrimSpace(c.TaggerModelDir) == "" && strings.TrimSpace(c.TaggerModelID) == "" {
			return errors.New("TAN_TAGGER_MODEL_ID must not be empty when TAN_TAGGER_MODEL_DIR is unset")
		}
		if strings.TrimSpace(c.TaggerModelDir) == "" && strings.TrimSpace(c.ModelCacheDir) == "" {
			return errors.New("TAN_MODEL_CACHE_DIR must not be empty when TAN_TAGGER_MODEL_DIR is unset")
		}
		switch c.TaggerExecutionProvider {
		case "", ExecutionProviderAuto, ExecutionProviderCUDA, ExecutionProviderOpenVINO, ExecutionProviderCPU:
		default:
			return fmt.Errorf("invalid TAN_TAGGER_EXECUTION_PROVIDER %q (expected: auto, cuda, openvino, cpu)", c.TaggerExecutionProvider)
		}
		if c.TaggerCUDADeviceID < 0 {
			return errors.New("TAN_TAGGER_CUDA_DEVICE_ID must be non-negative")
		}
		if c.TaggerIntraOpThreads < 0 {
			return errors.New("TAN_TAGGER_INTRA_OP_THREADS must be non-negative")
		}
		if c.TaggerInterOpThreads < 0 {
			return errors.New("TAN_TAGGER_INTER_OP_THREADS must be non-negative")
		}
		for name, val := range map[string]*float64{
			"TAN_TAGGER_THRESHOLD_GENERAL":   c.TaggerThresholdGeneral,
			"TAN_TAGGER_THRESHOLD_CHARACTER": c.TaggerThresholdCharacter,
			"TAN_TAGGER_THRESHOLD_COPYRIGHT": c.TaggerThresholdCopyright,
			"TAN_TAGGER_THRESHOLD_STYLE":     c.TaggerThresholdStyle,
			"TAN_TAGGER_THRESHOLD_META":      c.TaggerThresholdMeta,
			"TAN_TAGGER_THRESHOLD_RATING":    c.TaggerThresholdRating,
		} {
			if val != nil && (math.IsNaN(*val) || math.IsInf(*val, 0) || *val <= 0 || *val >= 1) {
				return fmt.Errorf("%s must be in (0, 1)", name)
			}
		}
	}
	if c.EnableVectorIndexWorker && c.VectorIndexMaintenanceInterval <= 0 {
		return errors.New("TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL must be positive")
	}
	if c.NeedsDB() && (c.DatabasePort <= 0 || c.DatabasePort > 65535) {
		return fmt.Errorf("TAN_DATABASE_PORT out of range: %d", c.DatabasePort)
	}
	return nil
}
