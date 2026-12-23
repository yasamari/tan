package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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
	Import  ImportConfig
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

// PostgresURI returns a libpq/psycopg-compatible postgresql:// connection URI for external tools such as gallery-dl.
func (c DBConfig) PostgresURI() (string, error) {
	if raw := strings.TrimSpace(c.URL); raw != "" {
		if strings.HasPrefix(raw, "postgres://") {
			return "postgresql://" + strings.TrimPrefix(raw, "postgres://"), nil
		}
		if strings.HasPrefix(raw, "postgresql://") {
			return raw, nil
		}
		return "", errors.New("TAN_DATABASE_URL must use postgres:// or postgresql:// scheme")
	}
	if sock := strings.TrimSpace(c.Socket); sock != "" {
		sockDir := filepath.Clean(sock)
		if strings.HasPrefix(filepath.Base(sockDir), ".s.PGSQL.") {
			sockDir = filepath.Dir(sockDir)
		}
		q := url.Values{}
		q.Set("host", sockDir)
		if c.Port > 0 {
			q.Set("port", strconv.Itoa(c.Port))
		}
		if c.User != "" {
			q.Set("user", c.User)
		}
		u := url.URL{
			Scheme:   "postgresql",
			Path:     "/" + c.Name,
			RawQuery: q.Encode(),
		}
		return u.String(), nil
	}
	return "", errors.New("either TAN_DATABASE_URL or TAN_DATABASE_SOCKET must be set")
}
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

// AuthConfig holds the single-password authentication and optional credential encryption key settings.
type AuthConfig struct {
	PasswordHash string        `envconfig:"TAN_PASSWORD_HASH"`
	SecretKey    string        `envconfig:"TAN_SECRET_KEY"`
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
// Periodic maintenance, tag index sync, and import schedules are managed globally in PostgreSQL.
type WorkerConfig struct {
	EnableImageVariantWorker bool `envconfig:"TAN_ENABLE_IMAGE_VARIANT_WORKER" default:"true"`
	ImageVariantConcurrency  int  `envconfig:"TAN_IMAGE_VARIANT_WORKER_CONCURRENCY" default:"4"`
	EnableValidationWorker   bool `envconfig:"TAN_ENABLE_VALIDATION_WORKER" default:"true"`
	ValidationConcurrency    int  `envconfig:"TAN_VALIDATION_WORKER_CONCURRENCY" default:"1"`
	EnableTaggerWorker       bool `envconfig:"TAN_ENABLE_TAGGER_WORKER" default:"true"`
	TaggerConcurrency        int  `envconfig:"TAN_TAGGER_WORKER_CONCURRENCY" default:"1"`
	EnableImportWorker       bool          `envconfig:"TAN_ENABLE_IMPORT_WORKER" default:"true"`
	ImportConcurrency        int           `envconfig:"TAN_IMPORT_WORKER_CONCURRENCY" default:"1"`
	RescueStuckJobsAfter     time.Duration `envconfig:"TAN_WORKER_RESCUE_STUCK_JOBS_AFTER" default:"0s"`
}

// ImportConfig holds per-instance gallery-dl binary configuration.
// Site cookies and extractor credentials are managed via the WebUI and stored encrypted in PostgreSQL.
type ImportConfig struct {
	GalleryDLBin string `envconfig:"TAN_GALLERY_DL_BIN" default:"gallery-dl"`
}

// HasWorkers reports whether any River background worker queue is enabled on this instance.
func (c WorkerConfig) HasWorkers() bool {
	return c.EnableImageVariantWorker || c.EnableValidationWorker || c.EnableTaggerWorker || c.EnableImportWorker
}

// NeedsONNX reports whether any ONNX inference worker is enabled on this instance.
func (c WorkerConfig) NeedsONNX() bool {
	return c.EnableTaggerWorker || c.EnableValidationWorker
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
	return c.HTTP.EnableAPI || c.Worker.EnableImageVariantWorker || c.Worker.EnableValidationWorker || c.Worker.EnableTaggerWorker || c.Worker.EnableImportWorker
}

// Load reads configuration from environment variables and applies defaults.
func Load() (Config, error) {
	var cfg Config
	for _, section := range []any{&cfg.DB, &cfg.HTTP, &cfg.Storage, &cfg.Auth, &cfg.ONNX, &cfg.Worker, &cfg.Import} {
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
	c.Auth.SecretKey = strings.TrimSpace(c.Auth.SecretKey)
	c.Auth.CookieName = strings.TrimSpace(c.Auth.CookieName)

	c.ONNX.ModelCacheDir = strings.TrimSpace(c.ONNX.ModelCacheDir)
	c.ONNX.HFToken = strings.TrimSpace(c.ONNX.HFToken)
	if c.ONNX.HFToken == "" {
		c.ONNX.HFToken = strings.TrimSpace(os.Getenv("HF_TOKEN"))
	}
	c.ONNX.ONNXRuntimeLibPath = strings.TrimSpace(c.ONNX.ONNXRuntimeLibPath)
	c.ONNX.ExecutionProvider = strings.ToLower(strings.TrimSpace(c.ONNX.ExecutionProvider))
	c.ONNX.OpenVINODeviceType = strings.TrimSpace(c.ONNX.OpenVINODeviceType)

	c.Import.GalleryDLBin = strings.TrimSpace(c.Import.GalleryDLBin)
	if c.Import.GalleryDLBin == "" {
		c.Import.GalleryDLBin = "gallery-dl"
	}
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
		return errors.New("at least one feature must be enabled (TAN_ENABLE_FRONTEND, TAN_ENABLE_API, TAN_ENABLE_IMAGE_VARIANT_WORKER, or TAN_ENABLE_TAGGER_WORKER)")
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
	if c.Worker.EnableValidationWorker && c.Worker.ValidationConcurrency < 1 {
		return errors.New("TAN_VALIDATION_WORKER_CONCURRENCY must be at least 1")
	}
	if c.Worker.EnableImportWorker && c.Worker.ImportConcurrency < 1 {
		return errors.New("TAN_IMPORT_WORKER_CONCURRENCY must be at least 1")
	}
	if c.Worker.EnableTaggerWorker && c.Worker.TaggerConcurrency < 1 {
		return errors.New("TAN_TAGGER_WORKER_CONCURRENCY must be at least 1")
	}
	if c.Worker.RescueStuckJobsAfter < 0 {
		return errors.New("TAN_WORKER_RESCUE_STUCK_JOBS_AFTER must be non-negative")
	}
	if c.Worker.NeedsONNX() {
		if c.ONNX.ModelCacheDir == "" {
			return errors.New("TAN_MODEL_CACHE_DIR must not be empty when ONNX workers are enabled")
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
