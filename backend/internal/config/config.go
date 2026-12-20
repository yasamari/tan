package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kelseyhightower/envconfig"
)

const (
	ExecutionProviderAuto     = "auto"
	ExecutionProviderCUDA     = "cuda"
	ExecutionProviderOpenVINO = "openvino"
	ExecutionProviderCPU      = "cpu"
)

// Config holds application runtime configuration grouped by feature.
type Config struct {
	DB      DBConfig
	HTTP    HTTPConfig
	Storage StorageConfig
	Auth    AuthConfig
	ONNX    ONNXConfig
	Worker  WorkerConfig
}

// DBConfig holds PostgreSQL connection and migration settings.
type DBConfig struct {
	URL         string `envconfig:"TAN_DATABASE_URL"`
	Socket      string `envconfig:"TAN_DATABASE_SOCKET"`
	Port        int    `envconfig:"TAN_DATABASE_PORT" default:"5432"`
	User        string `envconfig:"TAN_DATABASE_USER" default:"tan"`
	Name        string `envconfig:"TAN_DATABASE_NAME" default:"tan"`
	AutoMigrate bool   `envconfig:"TAN_AUTO_MIGRATE" default:"true"`
}

// HTTPConfig holds listener, frontend, and cross-origin settings.
type HTTPConfig struct {
	ListenAddr     string   `envconfig:"TAN_LISTEN_ADDR" default:"127.0.0.1:8080"`
	StaticDir      string   `envconfig:"TAN_STATIC_DIR"`
	EnableFrontend bool     `envconfig:"TAN_ENABLE_FRONTEND"`
	EnableAPI      bool     `envconfig:"TAN_ENABLE_API" default:"true"`
	TrustedOrigins []string `envconfig:"TAN_TRUSTED_ORIGINS"`
	TrustProxy     bool     `envconfig:"TAN_TRUST_PROXY" default:"false"`
}

// StorageConfig holds local blob storage settings.
type StorageConfig struct {
	Dir string `envconfig:"TAN_STORAGE_DIR" default:"./.data/storage"`
}

// AuthConfig holds the single-password authentication settings.
type AuthConfig struct {
	PasswordHash string        `envconfig:"TAN_PASSWORD_HASH"`
	CookieName   string        `envconfig:"TAN_COOKIE_NAME" default:"tan_session"`
	CookieSecure bool          `envconfig:"TAN_COOKIE_SECURE" default:"true"`
	SessionTTL   time.Duration `envconfig:"TAN_SESSION_TTL" default:"720h"`
}

// ONNXConfig holds per-instance ONNX Runtime and Hugging Face cache settings shared across all ML models.
// Model selection and task-specific parameters are managed globally in app_settings.
type ONNXConfig struct {
	ModelCacheDir      string        `envconfig:"TAN_MODEL_CACHE_DIR" default:"./.data/models"`
	HFToken            string        `envconfig:"TAN_HF_TOKEN"`
	ONNXRuntimeLibPath string        `envconfig:"TAN_ONNXRUNTIME_LIB_PATH"`
	ExecutionProvider  string        `envconfig:"TAN_ONNX_EXECUTION_PROVIDER" default:"auto"`
	CUDADeviceID       int           `envconfig:"TAN_ONNX_CUDA_DEVICE_ID" default:"0"`
	OpenVINODeviceType string        `envconfig:"TAN_ONNX_OPENVINO_DEVICE_TYPE" default:"AUTO"`
	IntraOpThreads     int           `envconfig:"TAN_ONNX_INTRA_OP_THREADS" default:"0"`
	InterOpThreads     int           `envconfig:"TAN_ONNX_INTER_OP_THREADS" default:"0"`
	IdleTimeout        time.Duration `envconfig:"TAN_ONNX_IDLE_TIMEOUT" default:"5m"`
}

// WorkerConfig holds River worker feature flags and concurrency settings.
type WorkerConfig struct {
	EnableImageVariantWorker       bool          `envconfig:"TAN_ENABLE_IMAGE_VARIANT_WORKER" default:"true"`
	ImageVariantConcurrency        int           `envconfig:"TAN_IMAGE_VARIANT_WORKER_CONCURRENCY" default:"4"`
	EnableTaggerWorker             bool          `envconfig:"TAN_ENABLE_TAGGER_WORKER" default:"true"`
	TaggerConcurrency              int           `envconfig:"TAN_TAGGER_WORKER_CONCURRENCY" default:"1"`
	EnableVectorIndexWorker        bool          `envconfig:"TAN_ENABLE_VECTOR_INDEX_WORKER" default:"true"`
	VectorIndexMaintenanceInterval time.Duration `envconfig:"TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL" default:"6h"`
	EnableTagIndexSyncWorker       bool          `envconfig:"TAN_ENABLE_TAG_INDEX_SYNC_WORKER" default:"true"`
	TagIndexSyncInterval           time.Duration `envconfig:"TAN_TAG_INDEX_SYNC_INTERVAL" default:"24h"`
	TagIndexBundleURL              string        `envconfig:"TAN_TAG_INDEX_BUNDLE_URL" default:"https://di.jannchie.com/index_bundle.bin"`
	TagIndexJaSupplementURL        string        `envconfig:"TAN_TAG_INDEX_JA_SUPPLEMENT_URL" default:"https://raw.githubusercontent.com/Jannchie/pictoria/main/server/data/tag.ja.json"`
}

// HasWorkers reports whether any River background worker queue is enabled on this instance.
func (c WorkerConfig) HasWorkers() bool {
	return c.EnableImageVariantWorker || c.EnableTaggerWorker || c.EnableVectorIndexWorker || c.EnableTagIndexSyncWorker
}

// HasWorkers reports whether any River background worker queue is enabled on this instance.
func (c Config) HasWorkers() bool {
	return c.Worker.HasWorkers()
}

// NeedsHTTP reports whether this instance runs an HTTP listener.
func (c Config) NeedsHTTP() bool {
	return c.HTTP.EnableFrontend || c.HTTP.EnableAPI
}

// NeedsDB reports whether this instance requires a PostgreSQL connection.
func (c Config) NeedsDB() bool {
	return c.HTTP.EnableAPI || c.HasWorkers()
}

// NeedsStorage reports whether this instance accesses image storage on disk.
func (c Config) NeedsStorage() bool {
	return c.HTTP.EnableAPI || c.Worker.EnableImageVariantWorker || c.Worker.EnableTaggerWorker
}

// Load reads configuration from environment variables and applies defaults.
func Load() (Config, error) {
	var cfg Config
	for _, section := range []any{&cfg.DB, &cfg.HTTP, &cfg.Storage, &cfg.Auth, &cfg.ONNX, &cfg.Worker} {
		if err := envconfig.Process("", section); err != nil {
			return Config{}, err
		}
	}
	cfg.normalize()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) normalize() {
	c.DB.URL = strings.TrimSpace(c.DB.URL)
	c.DB.Socket = strings.TrimSpace(c.DB.Socket)
	c.DB.User = strings.TrimSpace(c.DB.User)
	c.DB.Name = strings.TrimSpace(c.DB.Name)

	c.HTTP.ListenAddr = strings.TrimSpace(c.HTTP.ListenAddr)
	c.HTTP.StaticDir = strings.TrimSpace(c.HTTP.StaticDir)
	c.HTTP.TrustedOrigins = normalizeStringList(c.HTTP.TrustedOrigins)
	if _, ok := os.LookupEnv("TAN_ENABLE_FRONTEND"); !ok && c.HTTP.StaticDir != "" {
		c.HTTP.EnableFrontend = true
	}

	c.Storage.Dir = strings.TrimSpace(c.Storage.Dir)

	c.Auth.PasswordHash = strings.TrimSpace(c.Auth.PasswordHash)
	c.Auth.CookieName = strings.TrimSpace(c.Auth.CookieName)

	c.ONNX.ModelCacheDir = strings.TrimSpace(c.ONNX.ModelCacheDir)
	c.ONNX.HFToken = strings.TrimSpace(c.ONNX.HFToken)
	if c.ONNX.HFToken == "" {
		c.ONNX.HFToken = strings.TrimSpace(os.Getenv("HF_TOKEN"))
	}
	c.ONNX.ONNXRuntimeLibPath = strings.TrimSpace(c.ONNX.ONNXRuntimeLibPath)
	c.ONNX.ExecutionProvider = strings.ToLower(strings.TrimSpace(c.ONNX.ExecutionProvider))
	c.ONNX.OpenVINODeviceType = strings.TrimSpace(c.ONNX.OpenVINODeviceType)
	c.Worker.TagIndexBundleURL = strings.TrimSpace(c.Worker.TagIndexBundleURL)
	c.Worker.TagIndexJaSupplementURL = strings.TrimSpace(c.Worker.TagIndexJaSupplementURL)
}

func normalizeStringList(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Validate checks invariants across configuration fields.
func (c Config) Validate() error {
	if !c.HTTP.EnableFrontend && !c.HTTP.EnableAPI && !c.HasWorkers() {
		return errors.New("at least one feature must be enabled (TAN_ENABLE_FRONTEND, TAN_ENABLE_API, TAN_ENABLE_IMAGE_VARIANT_WORKER, TAN_ENABLE_TAGGER_WORKER, or TAN_ENABLE_VECTOR_INDEX_WORKER)")
	}
	if c.HTTP.EnableFrontend && c.HTTP.StaticDir == "" {
		return errors.New("TAN_STATIC_DIR must be set when TAN_ENABLE_FRONTEND is true")
	}
	if c.NeedsHTTP() && c.HTTP.ListenAddr == "" {
		return errors.New("TAN_LISTEN_ADDR must not be empty")
	}
	if c.HTTP.EnableAPI {
		if c.Auth.CookieName == "" {
			return errors.New("TAN_COOKIE_NAME must not be empty")
		}
		if c.Auth.SessionTTL <= 0 {
			return errors.New("TAN_SESSION_TTL must be positive")
		}
		if c.Auth.PasswordHash == "" {
			return errors.New("TAN_PASSWORD_HASH must be set when TAN_ENABLE_API is true")
		}
	}
	if c.NeedsStorage() {
		if c.Storage.Dir == "" {
			return errors.New("TAN_STORAGE_DIR must not be empty")
		}
	}
	if c.Worker.EnableImageVariantWorker && c.Worker.ImageVariantConcurrency < 1 {
		return errors.New("TAN_IMAGE_VARIANT_WORKER_CONCURRENCY must be at least 1")
	}
	if c.Worker.EnableTaggerWorker {
		if c.Worker.TaggerConcurrency < 1 {
			return errors.New("TAN_TAGGER_WORKER_CONCURRENCY must be at least 1")
		}
		if c.ONNX.ModelCacheDir == "" {
			return errors.New("TAN_MODEL_CACHE_DIR must not be empty when TAN_ENABLE_TAGGER_WORKER is true")
		}
		if err := validateExecutionProvider(c.ONNX.ExecutionProvider); err != nil {
			return fmt.Errorf("TAN_ONNX_EXECUTION_PROVIDER: %w", err)
		}
		if c.ONNX.CUDADeviceID < 0 {
			return errors.New("TAN_ONNX_CUDA_DEVICE_ID must be non-negative")
		}
		if c.ONNX.IntraOpThreads < 0 {
			return errors.New("TAN_ONNX_INTRA_OP_THREADS must be non-negative")
		}
		if c.ONNX.InterOpThreads < 0 {
			return errors.New("TAN_ONNX_INTER_OP_THREADS must be non-negative")
		}
		if c.ONNX.IdleTimeout < 0 {
			return errors.New("TAN_ONNX_IDLE_TIMEOUT must be non-negative")
		}
	}
	if c.Worker.EnableVectorIndexWorker && c.Worker.VectorIndexMaintenanceInterval <= 0 {
		return errors.New("TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL must be positive")
	}
	if c.Worker.EnableTagIndexSyncWorker && c.Worker.TagIndexSyncInterval <= 0 {
		return errors.New("TAN_TAG_INDEX_SYNC_INTERVAL must be positive")
	}
	if c.NeedsDB() {
		if err := validatePort(c.DB.Port); err != nil {
			return fmt.Errorf("TAN_DATABASE_PORT %w", err)
		}
	}
	return nil
}

func validatePort(port int) error {
	if port <= 0 || port > 65535 {
		return fmt.Errorf("out of range: %d (expected 1..65535)", port)
	}
	return nil
}

func validateExecutionProvider(provider string) error {
	switch provider {
	case "", ExecutionProviderAuto, ExecutionProviderCUDA, ExecutionProviderOpenVINO, ExecutionProviderCPU:
		return nil
	default:
		return fmt.Errorf("invalid execution provider %q (expected: auto, cuda, openvino, cpu)", provider)
	}
}
