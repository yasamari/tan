package config

import (
	"errors"
	"fmt"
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

type envSpec struct {
	ListenAddr        trimmedString         `envconfig:"TAN_LISTEN_ADDR" default:"127.0.0.1:8080"`
	DatabaseURL       trimmedString         `envconfig:"TAN_DATABASE_URL"`
	DatabaseSocket    trimmedString         `envconfig:"TAN_DATABASE_SOCKET"`
	DatabasePort      portNumber            `envconfig:"TAN_DATABASE_PORT" default:"5432"`
	DatabaseUser      trimmedString         `envconfig:"TAN_DATABASE_USER" default:"tan"`
	DatabaseName      trimmedString         `envconfig:"TAN_DATABASE_NAME" default:"tan"`
	CookieName        trimmedString         `envconfig:"TAN_COOKIE_NAME" default:"tan_session"`
	CookieSecure      bool                  `envconfig:"TAN_COOKIE_SECURE" default:"true"`
	SessionTTL        positiveDuration      `envconfig:"TAN_SESSION_TTL" default:"720h"`
	AllowRegistration bool                  `envconfig:"TAN_ALLOW_REGISTRATION" default:"true"`
	AutoMigrate       bool                  `envconfig:"TAN_AUTO_MIGRATE" default:"true"`
	StaticDir         trimmedString         `envconfig:"TAN_STATIC_DIR"`
	StorageDir        trimmedString         `envconfig:"TAN_STORAGE_DIR" default:"./.data/storage"`
	MaxUploadBytes    positiveInt64         `envconfig:"TAN_MAX_UPLOAD_BYTES" default:"52428800"`
	TrustedOrigins    commaSeparatedStrings `envconfig:"TAN_TRUSTED_ORIGINS"`
	TrustProxy        bool                  `envconfig:"TAN_TRUST_PROXY" default:"false"`

	EnableFrontend                 optionalBool     `envconfig:"TAN_ENABLE_FRONTEND"`
	EnableAPI                      bool             `envconfig:"TAN_ENABLE_API" default:"true"`
	EnableImageVariantWorker       bool             `envconfig:"TAN_ENABLE_IMAGE_VARIANT_WORKER" default:"true"`
	ImageVariantWorkerConcurrency  positiveInt      `envconfig:"TAN_IMAGE_VARIANT_WORKER_CONCURRENCY" default:"4"`
	EnableTaggerWorker             bool             `envconfig:"TAN_ENABLE_TAGGER_WORKER" default:"true"`
	TaggerWorkerConcurrency        positiveInt      `envconfig:"TAN_TAGGER_WORKER_CONCURRENCY" default:"1"`
	EnableVectorIndexWorker        bool             `envconfig:"TAN_ENABLE_VECTOR_INDEX_WORKER" default:"true"`
	VectorIndexMaintenanceInterval positiveDuration `envconfig:"TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL" default:"6h"`

	TaggerModelID            trimmedString     `envconfig:"TAN_TAGGER_MODEL_ID" default:"yasamari/pixai-tagger-v1.0-onnx"`
	TaggerModelRevision      trimmedString     `envconfig:"TAN_TAGGER_MODEL_REVISION" default:"main"`
	TaggerModelDir           trimmedString     `envconfig:"TAN_TAGGER_MODEL_DIR"`
	ModelCacheDir            trimmedString     `envconfig:"TAN_MODEL_CACHE_DIR" default:"./.data/models"`
	HFToken                  trimmedString     `envconfig:"TAN_HF_TOKEN"`
	FallbackHFToken          trimmedString     `envconfig:"HF_TOKEN"`
	ONNXRuntimeLibPath       trimmedString     `envconfig:"TAN_ONNXRUNTIME_LIB_PATH"`
	TaggerExecutionProvider  executionProvider `envconfig:"TAN_TAGGER_EXECUTION_PROVIDER" default:"auto"`
	TaggerCUDADeviceID       nonNegativeInt    `envconfig:"TAN_TAGGER_CUDA_DEVICE_ID" default:"0"`
	TaggerOpenVINODeviceType trimmedString     `envconfig:"TAN_TAGGER_OPENVINO_DEVICE_TYPE" default:"AUTO"`
	TaggerIntraOpThreads     nonNegativeInt    `envconfig:"TAN_TAGGER_INTRA_OP_THREADS" default:"0"`
	TaggerInterOpThreads     nonNegativeInt    `envconfig:"TAN_TAGGER_INTER_OP_THREADS" default:"0"`

	TaggerThresholdGeneral   optionalThreshold `envconfig:"TAN_TAGGER_THRESHOLD_GENERAL"`
	TaggerThresholdCharacter optionalThreshold `envconfig:"TAN_TAGGER_THRESHOLD_CHARACTER"`
	TaggerThresholdCopyright optionalThreshold `envconfig:"TAN_TAGGER_THRESHOLD_COPYRIGHT"`
	TaggerThresholdStyle     optionalThreshold `envconfig:"TAN_TAGGER_THRESHOLD_STYLE"`
	TaggerThresholdMeta      optionalThreshold `envconfig:"TAN_TAGGER_THRESHOLD_META"`
	TaggerThresholdRating    optionalThreshold `envconfig:"TAN_TAGGER_THRESHOLD_RATING"`
}

func (s envSpec) toConfig() Config {
	staticDir := string(s.StaticDir)
	enableFrontend := staticDir != ""
	if s.EnableFrontend.value != nil {
		enableFrontend = *s.EnableFrontend.value
	}

	hfToken := string(s.HFToken)
	if hfToken == "" {
		hfToken = string(s.FallbackHFToken)
	}

	return Config{
		ListenAddr:                     string(s.ListenAddr),
		DatabaseURL:                    string(s.DatabaseURL),
		DatabaseSocket:                 string(s.DatabaseSocket),
		DatabasePort:                   int(s.DatabasePort),
		DatabaseUser:                   string(s.DatabaseUser),
		DatabaseName:                   string(s.DatabaseName),
		CookieName:                     string(s.CookieName),
		CookieSecure:                   s.CookieSecure,
		SessionTTL:                     time.Duration(s.SessionTTL),
		AllowRegistration:              s.AllowRegistration,
		AutoMigrate:                    s.AutoMigrate,
		StaticDir:                      staticDir,
		StorageDir:                     string(s.StorageDir),
		MaxUploadBytes:                 int64(s.MaxUploadBytes),
		TrustedOrigins:                 []string(s.TrustedOrigins),
		TrustProxy:                     s.TrustProxy,
		EnableFrontend:                 enableFrontend,
		EnableAPI:                      s.EnableAPI,
		EnableImageVariantWorker:       s.EnableImageVariantWorker,
		ImageVariantWorkerConcurrency:  int(s.ImageVariantWorkerConcurrency),
		EnableTaggerWorker:             s.EnableTaggerWorker,
		TaggerWorkerConcurrency:        int(s.TaggerWorkerConcurrency),
		EnableVectorIndexWorker:        s.EnableVectorIndexWorker,
		VectorIndexMaintenanceInterval: time.Duration(s.VectorIndexMaintenanceInterval),
		TaggerModelID:                  string(s.TaggerModelID),
		TaggerModelRevision:            string(s.TaggerModelRevision),
		TaggerModelDir:                 string(s.TaggerModelDir),
		ModelCacheDir:                  string(s.ModelCacheDir),
		HFToken:                        hfToken,
		ONNXRuntimeLibPath:             string(s.ONNXRuntimeLibPath),
		TaggerExecutionProvider:        string(s.TaggerExecutionProvider),
		TaggerCUDADeviceID:             int(s.TaggerCUDADeviceID),
		TaggerOpenVINODeviceType:       string(s.TaggerOpenVINODeviceType),
		TaggerIntraOpThreads:           int(s.TaggerIntraOpThreads),
		TaggerInterOpThreads:           int(s.TaggerInterOpThreads),
		TaggerThresholdGeneral:         s.TaggerThresholdGeneral.value,
		TaggerThresholdCharacter:       s.TaggerThresholdCharacter.value,
		TaggerThresholdCopyright:       s.TaggerThresholdCopyright.value,
		TaggerThresholdStyle:           s.TaggerThresholdStyle.value,
		TaggerThresholdMeta:            s.TaggerThresholdMeta.value,
		TaggerThresholdRating:          s.TaggerThresholdRating.value,
	}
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

// NeedsVips reports whether this instance initializes libvips for uploaded image inspection or WebP conversion.
func (c Config) NeedsVips() bool {
	return c.EnableAPI || c.EnableImageVariantWorker
}

// Load reads configuration from environment variables and applies defaults.
func Load() (Config, error) {
	var spec envSpec
	if err := envconfig.Process("", &spec); err != nil {
		return Config{}, err
	}

	cfg := spec.toConfig()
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
		if err := validateExecutionProvider(c.TaggerExecutionProvider); err != nil {
			return fmt.Errorf("TAN_TAGGER_EXECUTION_PROVIDER: %w", err)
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
			if val != nil {
				if err := validateThreshold(*val); err != nil {
					return fmt.Errorf("%s %w", name, err)
				}
			}
		}
	}
	if c.EnableVectorIndexWorker && c.VectorIndexMaintenanceInterval <= 0 {
		return errors.New("TAN_VECTOR_INDEX_MAINTENANCE_INTERVAL must be positive")
	}
	if c.NeedsDB() {
		if err := validatePort(c.DatabasePort); err != nil {
			return fmt.Errorf("TAN_DATABASE_PORT %w", err)
		}
	}
	return nil
}
