package config

import (
	"errors"
	"fmt"
	"math"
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

	DefaultTaggerModelID = "yasamari/pixai-tagger-v1.0-onnx"
)

// Config holds application runtime configuration grouped by feature.
type Config struct {
	DB      DBConfig
	HTTP    HTTPConfig
	Storage StorageConfig
	Auth    AuthConfig
	Tagger  TaggerConfig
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

// StorageConfig holds blob storage and upload settings.
type StorageConfig struct {
	Dir            string `envconfig:"TAN_STORAGE_DIR" default:"./.data/storage"`
	MaxUploadBytes int64  `envconfig:"TAN_MAX_UPLOAD_BYTES" default:"52428800"`
}

// AuthConfig holds the single-password authentication settings.
type AuthConfig struct {
	PasswordHash string        `envconfig:"TAN_PASSWORD_HASH"`
	CookieName   string        `envconfig:"TAN_COOKIE_NAME" default:"tan_session"`
	CookieSecure bool          `envconfig:"TAN_COOKIE_SECURE" default:"true"`
	SessionTTL   time.Duration `envconfig:"TAN_SESSION_TTL" default:"720h"`
}

// TaggerConfig holds ONNX tagger model and runtime settings.
type TaggerConfig struct {
	ModelID            string   `envconfig:"TAN_TAGGER_MODEL_ID" default:"yasamari/pixai-tagger-v1.0-onnx"`
	ModelRevision      string   `envconfig:"TAN_TAGGER_MODEL_REVISION" default:"main"`
	ModelFile          string   `envconfig:"TAN_TAGGER_MODEL_FILE" default:"model.onnx"`
	ModelDir           string   `envconfig:"TAN_TAGGER_MODEL_DIR"`
	ModelCacheDir      string   `envconfig:"TAN_MODEL_CACHE_DIR" default:"./.data/models"`
	HFToken            string   `envconfig:"TAN_HF_TOKEN"`
	ONNXRuntimeLibPath string   `envconfig:"TAN_ONNXRUNTIME_LIB_PATH"`
	ExecutionProvider  string   `envconfig:"TAN_TAGGER_EXECUTION_PROVIDER" default:"auto"`
	CUDADeviceID       int      `envconfig:"TAN_TAGGER_CUDA_DEVICE_ID" default:"0"`
	OpenVINODeviceType string   `envconfig:"TAN_TAGGER_OPENVINO_DEVICE_TYPE" default:"AUTO"`
	IntraOpThreads     int           `envconfig:"TAN_TAGGER_INTRA_OP_THREADS" default:"0"`
	InterOpThreads     int           `envconfig:"TAN_TAGGER_INTER_OP_THREADS" default:"0"`
	IdleTimeout        time.Duration `envconfig:"TAN_TAGGER_IDLE_TIMEOUT" default:"5m"`
	ThresholdGeneral   *float64 `envconfig:"TAN_TAGGER_THRESHOLD_GENERAL"`
	ThresholdCharacter *float64 `envconfig:"TAN_TAGGER_THRESHOLD_CHARACTER"`
	ThresholdCopyright *float64 `envconfig:"TAN_TAGGER_THRESHOLD_COPYRIGHT"`
	ThresholdStyle     *float64 `envconfig:"TAN_TAGGER_THRESHOLD_STYLE"`
	ThresholdMeta      *float64 `envconfig:"TAN_TAGGER_THRESHOLD_META"`
	ThresholdRating    *float64 `envconfig:"TAN_TAGGER_THRESHOLD_RATING"`
}

// WorkerConfig holds River worker feature flags and concurrency settings.
type WorkerConfig struct {
	EnableImageVariantWorker       bool          `envconfig:"TAN_ENABLE_IMAGE_VARIANT_WORKER" default:"true"`
	ImageVariantConcurrency        int           `envconfig:"TAN_IMAGE_VARIANT_WORKER_CONCURRENCY" default:"4"`
	EnableTaggerWorker             bool          `envconfig:"TAN_ENABLE_TAGGER_WORKER" default:"true"`
	TaggerConcurrency              int           `envconfig:"TAN_TAGGER_WORKER_CONCURRENCY" default:"1"`
	EnableVectorIndexWorker        bool          `envconfig:"TAN_ENABLE_VECTOR_INDEX_WORKER" default:"true"`
	VectorIndexMaintenanceInterval time.Duration `envconfig:"TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL" default:"6h"`
}

// HasWorkers reports whether any River background worker queue is enabled on this instance.
func (c WorkerConfig) HasWorkers() bool {
	return c.EnableImageVariantWorker || c.EnableTaggerWorker || c.EnableVectorIndexWorker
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
	// Treat explicitly empty tagger threshold variables as unset so defaults remain nil.
	restoreEnv := make(map[string]string)
	for _, key := range []string{
		"TAN_TAGGER_THRESHOLD_GENERAL",
		"TAN_TAGGER_THRESHOLD_CHARACTER",
		"TAN_TAGGER_THRESHOLD_COPYRIGHT",
		"TAN_TAGGER_THRESHOLD_STYLE",
		"TAN_TAGGER_THRESHOLD_META",
		"TAN_TAGGER_THRESHOLD_RATING",
	} {
		if raw, ok := os.LookupEnv(key); ok && strings.TrimSpace(raw) == "" {
			restoreEnv[key] = raw
			_ = os.Unsetenv(key)
		}
	}
	defer func() {
		for key, raw := range restoreEnv {
			_ = os.Setenv(key, raw)
		}
	}()
	for _, section := range []any{&cfg.DB, &cfg.HTTP, &cfg.Storage, &cfg.Auth, &cfg.Tagger, &cfg.Worker} {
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

	c.Tagger.ModelID = strings.TrimSpace(c.Tagger.ModelID)
	c.Tagger.ModelRevision = strings.TrimSpace(c.Tagger.ModelRevision)
	c.Tagger.ModelFile = strings.TrimSpace(c.Tagger.ModelFile)
	c.Tagger.ModelDir = strings.TrimSpace(c.Tagger.ModelDir)
	c.Tagger.ModelCacheDir = strings.TrimSpace(c.Tagger.ModelCacheDir)
	c.Tagger.HFToken = strings.TrimSpace(c.Tagger.HFToken)
	if c.Tagger.HFToken == "" {
		c.Tagger.HFToken = strings.TrimSpace(os.Getenv("HF_TOKEN"))
	}
	c.Tagger.ONNXRuntimeLibPath = strings.TrimSpace(c.Tagger.ONNXRuntimeLibPath)
	c.Tagger.ExecutionProvider = strings.ToLower(strings.TrimSpace(c.Tagger.ExecutionProvider))
	c.Tagger.OpenVINODeviceType = strings.TrimSpace(c.Tagger.OpenVINODeviceType)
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
		if c.Storage.MaxUploadBytes <= 0 {
			return errors.New("TAN_MAX_UPLOAD_BYTES must be positive")
		}
	}
	if c.Worker.EnableImageVariantWorker && c.Worker.ImageVariantConcurrency < 1 {
		return errors.New("TAN_IMAGE_VARIANT_WORKER_CONCURRENCY must be at least 1")
	}
	if c.Worker.EnableTaggerWorker {
		if c.Worker.TaggerConcurrency < 1 {
			return errors.New("TAN_TAGGER_WORKER_CONCURRENCY must be at least 1")
		}
		if c.Tagger.ModelDir == "" && c.Tagger.ModelID == "" {
			return errors.New("TAN_TAGGER_MODEL_ID must not be empty when TAN_TAGGER_MODEL_DIR is unset")
		}
		if c.Tagger.ModelDir == "" && c.Tagger.ModelCacheDir == "" {
			return errors.New("TAN_MODEL_CACHE_DIR must not be empty when TAN_TAGGER_MODEL_DIR is unset")
		}
		if err := validateExecutionProvider(c.Tagger.ExecutionProvider); err != nil {
			return fmt.Errorf("TAN_TAGGER_EXECUTION_PROVIDER: %w", err)
		}
		if c.Tagger.CUDADeviceID < 0 {
			return errors.New("TAN_TAGGER_CUDA_DEVICE_ID must be non-negative")
		}
		if c.Tagger.IntraOpThreads < 0 {
			return errors.New("TAN_TAGGER_INTRA_OP_THREADS must be non-negative")
		}
		if c.Tagger.InterOpThreads < 0 {
			return errors.New("TAN_TAGGER_INTER_OP_THREADS must be non-negative")
		}
		if c.Tagger.IdleTimeout < 0 {
			return errors.New("TAN_TAGGER_IDLE_TIMEOUT must be non-negative")
		}
		for name, val := range map[string]*float64{
			"TAN_TAGGER_THRESHOLD_GENERAL":   c.Tagger.ThresholdGeneral,
			"TAN_TAGGER_THRESHOLD_CHARACTER": c.Tagger.ThresholdCharacter,
			"TAN_TAGGER_THRESHOLD_COPYRIGHT": c.Tagger.ThresholdCopyright,
			"TAN_TAGGER_THRESHOLD_STYLE":     c.Tagger.ThresholdStyle,
			"TAN_TAGGER_THRESHOLD_META":      c.Tagger.ThresholdMeta,
			"TAN_TAGGER_THRESHOLD_RATING":    c.Tagger.ThresholdRating,
		} {
			if val != nil {
				if err := validateThreshold(*val); err != nil {
					return fmt.Errorf("%s %w", name, err)
				}
			}
		}
	}
	if c.Worker.EnableVectorIndexWorker && c.Worker.VectorIndexMaintenanceInterval <= 0 {
		return errors.New("TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL must be positive")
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

func validateThreshold(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v >= 1 {
		return errors.New("must be in (0, 1)")
	}
	return nil
}
