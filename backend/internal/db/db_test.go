package db

import (
	"testing"

	"github.com/yasamari/tan/backend/internal/config"
)

func TestBuildPoolConfig(t *testing.T) {
	t.Run("database url", func(t *testing.T) {
		cfg := config.Config{
			DatabaseURL: "postgres://tan:secret@127.0.0.1:5432/tan?sslmode=disable",
		}
		poolCfg, err := buildPoolConfig(cfg)
		if err != nil {
			t.Fatalf("buildPoolConfig(url) error = %v", err)
		}
		if poolCfg.ConnConfig.Host != "127.0.0.1" || poolCfg.ConnConfig.Database != "tan" {
			t.Errorf("unexpected conn config: host=%q db=%q", poolCfg.ConnConfig.Host, poolCfg.ConnConfig.Database)
		}
	})

	t.Run("database socket directory", func(t *testing.T) {
		cfg := config.Config{
			DatabaseSocket: "/run/postgresql",
			DatabasePort:   5432,
			DatabaseUser:   "tan",
			DatabaseName:   "tan",
		}
		poolCfg, err := buildPoolConfig(cfg)
		if err != nil {
			t.Fatalf("buildPoolConfig(socket dir) error = %v", err)
		}
		if poolCfg.ConnConfig.Host != "/run/postgresql" || poolCfg.ConnConfig.Port != 5432 {
			t.Errorf("unexpected socket conn config: host=%q port=%d", poolCfg.ConnConfig.Host, poolCfg.ConnConfig.Port)
		}
	})

	t.Run("database socket file path trims .s.PGSQL suffix", func(t *testing.T) {
		cfg := config.Config{
			DatabaseSocket: "/tmp/pgsock/.s.PGSQL.15432",
			DatabasePort:   15432,
			DatabaseUser:   "tan",
			DatabaseName:   "tan",
		}
		poolCfg, err := buildPoolConfig(cfg)
		if err != nil {
			t.Fatalf("buildPoolConfig(socket file) error = %v", err)
		}
		if poolCfg.ConnConfig.Host != "/tmp/pgsock" || poolCfg.ConnConfig.Port != 15432 {
			t.Errorf("unexpected socket conn config: host=%q port=%d", poolCfg.ConnConfig.Host, poolCfg.ConnConfig.Port)
		}
	})

	t.Run("missing url and socket returns error", func(t *testing.T) {
		if _, err := buildPoolConfig(config.Config{}); err == nil {
			t.Fatal("expected error when neither URL nor socket is provided")
		}
	})
}
