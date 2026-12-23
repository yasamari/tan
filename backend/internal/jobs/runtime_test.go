package jobs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/yasamari/tan/backend/internal/config"
)

func TestResolveRescueStuckJobsAfter(t *testing.T) {
	t.Run("uses 7-day default when import worker is enabled and override is unset", func(t *testing.T) {
		got := resolveRescueStuckJobsAfter(config.WorkerConfig{
			EnableImportWorker: true,
		})
		assert.Equal(t, 7*24*time.Hour, got)
	})

	t.Run("defers to River default when import worker is disabled and override is unset", func(t *testing.T) {
		got := resolveRescueStuckJobsAfter(config.WorkerConfig{
			EnableImportWorker: false,
		})
		assert.Equal(t, time.Duration(0), got)
	})

	t.Run("honors explicit override regardless of import worker flag", func(t *testing.T) {
		got := resolveRescueStuckJobsAfter(config.WorkerConfig{
			EnableImportWorker:   true,
			RescueStuckJobsAfter: 48 * time.Hour,
		})
		assert.Equal(t, 48*time.Hour, got)

		gotDisabled := resolveRescueStuckJobsAfter(config.WorkerConfig{
			EnableImportWorker:   false,
			RescueStuckJobsAfter: 2 * time.Hour,
		})
		assert.Equal(t, 2*time.Hour, gotDisabled)
	})
}
