package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/samber/do/v2"
)

var _ do.ShutdownerWithContextAndError = (*Service)(nil)

// Service manages globally shared settings with an in-memory atomic snapshot
// synchronized across instances via PostgreSQL LISTEN/NOTIFY.
type Service struct {
	repo   Repository
	pool   *pgxpool.Pool
	logger *slog.Logger

	current atomic.Pointer[Snapshot]

	mu        sync.RWMutex
	listeners []func(Snapshot)

	lifeMu sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewService constructs a Service initialized with built-in defaults.
func NewService(repo Repository, pool *pgxpool.Pool, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Service{
		repo:   repo,
		pool:   pool,
		logger: logger,
	}
	def := DefaultSnapshot()
	s.current.Store(&def)
	return s
}

// Snapshot returns the current effective settings snapshot.
func (s *Service) Snapshot() Snapshot {
	snap := s.current.Load()
	if snap == nil {
		return DefaultSnapshot()
	}
	return snap.Clone()
}

// TaggerSettings returns the current effective tagger settings.
func (s *Service) TaggerSettings() TaggerSettings {
	return s.Snapshot().Tagger
}

// MaxUploadBytes returns the current effective maximum upload size in bytes.
func (s *Service) MaxUploadBytes() int64 {
	return s.Snapshot().Upload.MaxUploadBytes
}

// VectorIndexSettings returns the current effective vector index maintenance settings.
func (s *Service) VectorIndexSettings() VectorIndexSettings {
	return s.Snapshot().VectorIndex
}

// TagIndexSettings returns the current effective tag index sync settings.
func (s *Service) TagIndexSettings() TagIndexSettings {
	return s.Snapshot().TagIndex
}

// OnChange registers a callback invoked whenever the settings snapshot changes.
func (s *Service) OnChange(fn func(Snapshot)) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	s.listeners = append(s.listeners, fn)
	s.mu.Unlock()
}

// Reload reads all settings from PostgreSQL, updates the in-memory snapshot, and notifies listeners.
func (s *Service) Reload(ctx context.Context) (Snapshot, error) {
	if s.repo == nil {
		return s.Snapshot(), errors.New("settings repository is not configured")
	}
	rows, err := s.repo.List(ctx)
	if err != nil {
		return s.Snapshot(), err
	}

	next := DefaultSnapshot()
	for _, row := range rows {
		switch row.Key {
		case KeyTagger:
			var ts TaggerSettings
			if err := json.Unmarshal(row.Value, &ts); err != nil {
				s.logger.Warn("ignoring malformed tagger settings in database", "error", err)
				continue
			}
			ts = ts.Normalize()
			if err := ts.Validate(); err != nil {
				s.logger.Warn("ignoring invalid tagger settings in database", "error", err)
				continue
			}
			t := row.UpdatedAt
			next.Tagger = ts
			next.TaggerIsDefault = false
			next.TaggerUpdatedAt = &t

		case KeyUpload:
			var us UploadSettings
			if err := json.Unmarshal(row.Value, &us); err != nil {
				s.logger.Warn("ignoring malformed upload settings in database", "error", err)
				continue
			}
			if err := us.Validate(); err != nil {
				s.logger.Warn("ignoring invalid upload settings in database", "error", err)
				continue
			}
			t := row.UpdatedAt
			next.Upload = us
			next.UploadIsDefault = false
			next.UploadUpdatedAt = &t

		case KeyVectorIndex:
			var vs VectorIndexSettings
			if err := json.Unmarshal(row.Value, &vs); err != nil {
				s.logger.Warn("ignoring malformed vector_index settings in database", "error", err)
				continue
			}
			vs = vs.Normalize()
			if err := vs.Validate(); err != nil {
				s.logger.Warn("ignoring invalid vector_index settings in database", "error", err)
				continue
			}
			t := row.UpdatedAt
			next.VectorIndex = vs
			next.VectorIndexIsDefault = false
			next.VectorIndexUpdatedAt = &t

		case KeyTagIndex:
			var tis TagIndexSettings
			if err := json.Unmarshal(row.Value, &tis); err != nil {
				s.logger.Warn("ignoring malformed tag_index settings in database", "error", err)
				continue
			}
			tis = tis.Normalize()
			if err := tis.Validate(); err != nil {
				s.logger.Warn("ignoring invalid tag_index settings in database", "error", err)
				continue
			}
			t := row.UpdatedAt
			next.TagIndex = tis
			next.TagIndexIsDefault = false
			next.TagIndexUpdatedAt = &t
		}
	}

	s.apply(next)
	return next.Clone(), nil
}

// UpdateTagger validates and persists tagger settings, broadcasts a notification, and updates locally.
func (s *Service) UpdateTagger(ctx context.Context, next TaggerSettings) (Snapshot, error) {
	next = next.Normalize()
	if err := next.Validate(); err != nil {
		return s.Snapshot(), err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return s.Snapshot(), fmt.Errorf("marshal tagger settings: %w", err)
	}
	updatedAt, err := s.repo.UpsertAndNotify(ctx, KeyTagger, raw)
	if err != nil {
		return s.Snapshot(), err
	}
	snap := s.Snapshot()
	snap.Tagger = next
	snap.TaggerIsDefault = false
	snap.TaggerUpdatedAt = &updatedAt
	s.apply(snap)
	return snap.Clone(), nil
}

// ResetTagger deletes the DB override for tagger settings, reverting to built-in defaults.
func (s *Service) ResetTagger(ctx context.Context) (Snapshot, error) {
	if err := s.repo.DeleteAndNotify(ctx, KeyTagger); err != nil {
		return s.Snapshot(), err
	}
	snap := s.Snapshot()
	snap.Tagger = DefaultTaggerSettings()
	snap.TaggerIsDefault = true
	snap.TaggerUpdatedAt = nil
	s.apply(snap)
	return snap.Clone(), nil
}

// UpdateUpload validates and persists upload settings, broadcasts a notification, and updates locally.
func (s *Service) UpdateUpload(ctx context.Context, next UploadSettings) (Snapshot, error) {
	if err := next.Validate(); err != nil {
		return s.Snapshot(), err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return s.Snapshot(), fmt.Errorf("marshal upload settings: %w", err)
	}
	updatedAt, err := s.repo.UpsertAndNotify(ctx, KeyUpload, raw)
	if err != nil {
		return s.Snapshot(), err
	}
	snap := s.Snapshot()
	snap.Upload = next
	snap.UploadIsDefault = false
	snap.UploadUpdatedAt = &updatedAt
	s.apply(snap)
	return snap.Clone(), nil
}

// ResetUpload deletes the DB override for upload settings, reverting to built-in defaults.
func (s *Service) ResetUpload(ctx context.Context) (Snapshot, error) {
	if err := s.repo.DeleteAndNotify(ctx, KeyUpload); err != nil {
		return s.Snapshot(), err
	}
	snap := s.Snapshot()
	snap.Upload = DefaultUploadSettings()
	snap.UploadIsDefault = true
	snap.UploadUpdatedAt = nil
	s.apply(snap)
	return snap.Clone(), nil
}

// UpdateVectorIndex validates and persists vector index maintenance settings.
func (s *Service) UpdateVectorIndex(ctx context.Context, next VectorIndexSettings) (Snapshot, error) {
	next = next.Normalize()
	if err := next.Validate(); err != nil {
		return s.Snapshot(), err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return s.Snapshot(), fmt.Errorf("marshal vector_index settings: %w", err)
	}
	updatedAt, err := s.repo.UpsertAndNotify(ctx, KeyVectorIndex, raw)
	if err != nil {
		return s.Snapshot(), err
	}
	snap := s.Snapshot()
	snap.VectorIndex = next
	snap.VectorIndexIsDefault = false
	snap.VectorIndexUpdatedAt = &updatedAt
	s.apply(snap)
	return snap.Clone(), nil
}

// ResetVectorIndex deletes the DB override for vector index maintenance settings.
func (s *Service) ResetVectorIndex(ctx context.Context) (Snapshot, error) {
	if err := s.repo.DeleteAndNotify(ctx, KeyVectorIndex); err != nil {
		return s.Snapshot(), err
	}
	snap := s.Snapshot()
	snap.VectorIndex = DefaultVectorIndexSettings()
	snap.VectorIndexIsDefault = true
	snap.VectorIndexUpdatedAt = nil
	s.apply(snap)
	return snap.Clone(), nil
}

// UpdateTagIndex validates and persists tag index sync settings.
func (s *Service) UpdateTagIndex(ctx context.Context, next TagIndexSettings) (Snapshot, error) {
	next = next.Normalize()
	if err := next.Validate(); err != nil {
		return s.Snapshot(), err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return s.Snapshot(), fmt.Errorf("marshal tag_index settings: %w", err)
	}
	updatedAt, err := s.repo.UpsertAndNotify(ctx, KeyTagIndex, raw)
	if err != nil {
		return s.Snapshot(), err
	}
	snap := s.Snapshot()
	snap.TagIndex = next
	snap.TagIndexIsDefault = false
	snap.TagIndexUpdatedAt = &updatedAt
	s.apply(snap)
	return snap.Clone(), nil
}

// ResetTagIndex deletes the DB override for tag index sync settings.
func (s *Service) ResetTagIndex(ctx context.Context) (Snapshot, error) {
	if err := s.repo.DeleteAndNotify(ctx, KeyTagIndex); err != nil {
		return s.Snapshot(), err
	}
	snap := s.Snapshot()
	snap.TagIndex = DefaultTagIndexSettings()
	snap.TagIndexIsDefault = true
	snap.TagIndexUpdatedAt = nil
	s.apply(snap)
	return snap.Clone(), nil
}

func (s *Service) apply(snap Snapshot) {
	stored := snap.Clone()
	s.current.Store(&stored)

	s.mu.RLock()
	cbs := append([]func(Snapshot){}, s.listeners...)
	s.mu.RUnlock()

	for _, fn := range cbs {
		fn(stored.Clone())
	}
}

// StartListener starts a background goroutine that listens for PostgreSQL NOTIFY messages
// on NotifyChannel and reloads settings on each notification and reconnect.
func (s *Service) StartListener(ctx context.Context) error {
	if s.pool == nil {
		return nil
	}
	s.lifeMu.Lock()
	defer s.lifeMu.Unlock()
	if s.cancel != nil {
		return nil
	}
	listenCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.cancel = cancel
	s.done = done
	go s.runListener(listenCtx, done)
	return nil
}

func (s *Service) runListener(ctx context.Context, done chan struct{}) {
	defer close(done)

	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		err := s.listenOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.logger.Warn("app_settings listener disconnected, reconnecting", "error", err, "backoff", backoff.String())
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if backoff < maxBackoff {
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

func (s *Service) listenOnce(ctx context.Context) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire listen connection: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "LISTEN "+NotifyChannel); err != nil {
		return fmt.Errorf("listen %s: %w", NotifyChannel, err)
	}

	// Reload on every (re)connect so notifications missed during disconnect are not lost.
	if _, err := s.Reload(ctx); err != nil && ctx.Err() == nil {
		s.logger.Warn("failed to reload app_settings on listener connect", "error", err)
	}

	for {
		note, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return err
		}
		s.logger.Info("app_settings change notification received", "channel", note.Channel, "payload", note.Payload)
		reloadCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if _, err := s.Reload(reloadCtx); err != nil && ctx.Err() == nil {
			s.logger.Warn("failed to reload app_settings after notification", "error", err)
		}
		cancel()
	}
}

// Shutdown stops the background LISTEN goroutine if running.
func (s *Service) Shutdown(ctx context.Context) error {
	s.lifeMu.Lock()
	cancel := s.cancel
	done := s.done
	s.cancel = nil
	s.done = nil
	s.lifeMu.Unlock()

	if cancel == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
