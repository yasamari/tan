package db

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/config"
)

func TestBuildPoolConfig(t *testing.T) {
	t.Run("database url", func(t *testing.T) {
		cfg := config.Config{DB: config.DBConfig{
			URL: "postgres://tan:secret@127.0.0.1:5432/tan?sslmode=disable",
		}}
		poolCfg, err := buildPoolConfig(cfg)
		require.NoError(t, err)
		assert.Equal(t, "127.0.0.1", poolCfg.ConnConfig.Host)
		assert.Equal(t, "tan", poolCfg.ConnConfig.Database)
	})

	t.Run("database socket directory", func(t *testing.T) {
		cfg := config.Config{DB: config.DBConfig{
			Socket: "/run/postgresql",
			Port:   5432,
			User:   "tan",
			Name:   "tan",
		}}
		poolCfg, err := buildPoolConfig(cfg)
		require.NoError(t, err)
		assert.Equal(t, "/run/postgresql", poolCfg.ConnConfig.Host)
		assert.Equal(t, uint16(5432), poolCfg.ConnConfig.Port)
	})

	t.Run("database socket file path trims .s.PGSQL suffix", func(t *testing.T) {
		cfg := config.Config{DB: config.DBConfig{
			Socket: "/tmp/pgsock/.s.PGSQL.15432",
			Port:   15432,
			User:   "tan",
			Name:   "tan",
		}}
		poolCfg, err := buildPoolConfig(cfg)
		require.NoError(t, err)
		assert.Equal(t, "/tmp/pgsock", poolCfg.ConnConfig.Host)
		assert.Equal(t, uint16(15432), poolCfg.ConnConfig.Port)
	})

	t.Run("missing url and socket returns error", func(t *testing.T) {
		_, err := buildPoolConfig(config.Config{})
		require.Error(t, err)
	})
}

func TestHandleLifecycleGuards(t *testing.T) {
	var nilHandle *Handle
	require.Error(t, nilHandle.HealthCheck(context.Background()))
	require.NoError(t, nilHandle.Shutdown())

	emptyHandle := &Handle{}
	require.Error(t, emptyHandle.HealthCheck(context.Background()))
	require.NoError(t, emptyHandle.Shutdown())
}
