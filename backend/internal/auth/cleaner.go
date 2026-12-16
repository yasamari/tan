package auth

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/samber/do/v2"
)

var _ do.ShutdownerWithContextAndError = (*SessionCleaner)(nil)

// SessionCleaner periodically purges expired sessions from the repository.
type SessionCleaner struct {
	svc      *Service
	logger   *slog.Logger
	interval time.Duration

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewSessionCleaner constructs a SessionCleaner with the given cleanup interval.
func NewSessionCleaner(svc *Service, logger *slog.Logger, interval time.Duration) *SessionCleaner {
	if logger == nil {
		logger = slog.Default()
	}
	if interval <= 0 {
		interval = time.Hour
	}
	return &SessionCleaner{
		svc:      svc,
		logger:   logger,
		interval: interval,
	}
}

// Start launches the periodic cleanup loop until ctx is cancelled or Shutdown is called.
func (c *SessionCleaner) Start(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		return
	}

	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	c.cancel = cancel
	c.done = done

	go func() {
		defer close(done)
		ticker := time.NewTicker(c.interval)
		defer ticker.Stop()

		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				cleanCtx, cleanCancel := context.WithTimeout(loopCtx, 15*time.Second)
				deleted, err := c.svc.CleanupExpiredSessions(cleanCtx)
				cleanCancel()
				if err != nil {
					c.logger.Warn("expired session cleanup failed", "error", err)
				} else if deleted > 0 {
					c.logger.Info("cleaned up expired sessions", "count", deleted)
				}
			}
		}
	}()
}

// Shutdown stops the cleanup loop and waits for the background goroutine to exit.
func (c *SessionCleaner) Shutdown(ctx context.Context) error {
	c.mu.Lock()
	cancel := c.cancel
	done := c.done
	c.cancel = nil
	c.done = nil
	c.mu.Unlock()

	if cancel == nil {
		return nil
	}
	cancel()
	if done == nil {
		return nil
	}

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
