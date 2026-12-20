package ml

import (
	"errors"
	"log/slog"
	"sync"
)

// Model is the minimal lifecycle contract for any managed ML model instance.
type Model interface {
	Shutdown() error
}

// SlotOptions configures how ModelSlot constructs, compares, and updates model instances.
type SlotOptions[T Model, C any] struct {
	// Factory builds a new model instance for the given config.
	Factory func(cfg C) T
	// NeedsReload reports whether changing from prev to next requires replacing the model instance.
	NeedsReload func(prev, next C) bool
	// TryUpdate attempts to apply non-reload config changes to an active instance in place.
	// Returning nil indicates success; returning an error logs a warning and leaves the previous config active.
	TryUpdate func(active T, next C) error
	// Logger receives lifecycle log messages.
	Logger *slog.Logger
}

// ModelSlot manages lazy instantiation, safe hot-swapping, and shutdown for any
// configurable ML model type T driven by configuration C.
type ModelSlot[T Model, C any] struct {
	factory     func(cfg C) T
	needsReload func(prev, next C) bool
	tryUpdate   func(active T, next C) error
	logger      *slog.Logger

	mu        sync.Mutex
	desired   C
	active    T
	hasActive bool
	activeCfg C
	closed    bool
}

// NewModelSlot constructs a ModelSlot initialized with initial configuration.
func NewModelSlot[T Model, C any](initial C, opts SlotOptions[T, C]) *ModelSlot[T, C] {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &ModelSlot[T, C]{
		factory:     opts.Factory,
		needsReload: opts.NeedsReload,
		tryUpdate:   opts.TryUpdate,
		logger:      logger,
		desired:     initial,
	}
}

// Config returns the latest desired configuration.
func (s *ModelSlot[T, C]) Config() C {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.desired
}

// Update records a new desired configuration.
// If an instance is active and NeedsReload returns false, TryUpdate is invoked in place.
// Otherwise the new instance is lazily created on the next Acquire call.
func (s *ModelSlot[T, C]) Update(next C) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return
	}
	s.desired = next
	if !s.hasActive {
		return
	}
	if s.needsReload != nil && s.needsReload(s.activeCfg, next) {
		s.logger.Info("model configuration changed; will reload on next inference")
		return
	}
	if s.tryUpdate != nil {
		if err := s.tryUpdate(s.active, next); err != nil {
			s.logger.Warn("failed to update model configuration in place", "error", err)
			return
		}
		s.activeCfg = next
	}
}

// Acquire returns an active model instance matching the latest desired configuration.
// When a previous instance is replaced, it is shut down outside the lock.
func (s *ModelSlot[T, C]) Acquire() (T, error) {
	var zero T

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return zero, errors.New("model slot is closed")
	}
	if s.factory == nil {
		s.mu.Unlock()
		return zero, errors.New("model factory is not configured")
	}
	if s.hasActive && (s.needsReload == nil || !s.needsReload(s.activeCfg, s.desired)) {
		active := s.active
		s.mu.Unlock()
		return active, nil
	}

	next := s.factory(s.desired)
	old := s.active
	hadOld := s.hasActive
	s.active = next
	s.activeCfg = s.desired
	s.hasActive = true
	s.mu.Unlock()

	if hadOld {
		if err := old.Shutdown(); err != nil {
			s.logger.Warn("failed to shut down previous model instance", "error", err)
		}
	}
	return next, nil
}

// Shutdown permanently closes the slot and shuts down any active model instance.
func (s *ModelSlot[T, C]) Shutdown() error {
	s.mu.Lock()
	s.closed = true
	active := s.active
	hadActive := s.hasActive
	var zero T
	s.active = zero
	s.hasActive = false
	s.mu.Unlock()

	if hadActive {
		return active.Shutdown()
	}
	return nil
}
