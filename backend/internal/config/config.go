package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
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
}

// Load reads configuration from environment variables and applies defaults.
func Load() (Config, error) {
	cfg := Config{
		ListenAddr:        envString("TAN_LISTEN_ADDR", "127.0.0.1:8080"),
		DatabaseURL:       strings.TrimSpace(os.Getenv("TAN_DATABASE_URL")),
		DatabaseSocket:    strings.TrimSpace(os.Getenv("TAN_DATABASE_SOCKET")),
		DatabasePort:      5432,
		DatabaseUser:      envString("TAN_DATABASE_USER", "tan"),
		DatabaseName:      envString("TAN_DATABASE_NAME", "tan"),
		CookieName:        envString("TAN_COOKIE_NAME", "tan_session"),
		CookieSecure:      true,
		SessionTTL:        720 * time.Hour,
		AllowRegistration: true,
		AutoMigrate:       true,
		StaticDir:         strings.TrimSpace(os.Getenv("TAN_STATIC_DIR")),
		StorageDir:        envString("TAN_STORAGE_DIR", "./.data/storage"),
		MaxUploadBytes:    50 * 1024 * 1024,
		TrustProxy:        false,
	}

	var err error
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
	if strings.TrimSpace(c.ListenAddr) == "" {
		return errors.New("TAN_LISTEN_ADDR must not be empty")
	}
	if strings.TrimSpace(c.CookieName) == "" {
		return errors.New("TAN_COOKIE_NAME must not be empty")
	}
	if c.SessionTTL <= 0 {
		return errors.New("TAN_SESSION_TTL must be positive")
	}
	if strings.TrimSpace(c.StorageDir) == "" {
		return errors.New("TAN_STORAGE_DIR must not be empty")
	}
	if c.MaxUploadBytes <= 0 {
		return errors.New("TAN_MAX_UPLOAD_BYTES must be positive")
	}
	if c.DatabasePort <= 0 || c.DatabasePort > 65535 {
		return fmt.Errorf("TAN_DATABASE_PORT out of range: %d", c.DatabasePort)
	}
	return nil
}

func envString(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return fallback
}

func envBool(key string, fallback bool) (bool, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return false, fmt.Errorf("invalid boolean for %s: %w", key, err)
	}
	return parsed, nil
}

func envInt(key string, fallback int) (int, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("invalid integer for %s: %w", key, err)
	}
	return parsed, nil
}

func envInt64(key string, fallback int64) (int64, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid integer for %s: %w", key, err)
	}
	return parsed, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("invalid duration for %s: %w", key, err)
	}
	return parsed, nil
}
