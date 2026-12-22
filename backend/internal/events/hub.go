package events

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/samber/do/v2"
)

const defaultSubscriberBuffer = 512

var _ do.ShutdownerWithContextAndError = (*Hub)(nil)

// Hub fans out SSEEvent messages to connected HTTP clients without blocking on slow readers.
type Hub struct {
	logger *slog.Logger

	mu     sync.RWMutex
	closed bool
	subs   map[chan SSEEvent]struct{}
}

// NewHub constructs an empty SSE broadcast Hub.
func NewHub(logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{
		logger: logger,
		subs:   make(map[chan SSEEvent]struct{}),
	}
}

// Subscribe registers a client channel and returns a receive-only view plus an unsubscribe function.
// If the hub is already closed, the returned channel is already closed.
func (h *Hub) Subscribe() (<-chan SSEEvent, func()) {
	ch := make(chan SSEEvent, defaultSubscriberBuffer)
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	h.subs[ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			if _, ok := h.subs[ch]; ok {
				delete(h.subs, ch)
				close(ch)
			}
			h.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// Broadcast delivers ev to every connected subscriber without blocking.
// Slow subscribers whose buffer is full drop the oldest/latest event rather than stalling delivery.
func (h *Hub) Broadcast(ev SSEEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return
	}
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
			h.logger.Warn("dropping sse event for slow client", "event", ev.Event)
		}
	}
}

// HandleImageEvent parses a PostgreSQL NOTIFY payload from ChannelImageEvents and broadcasts it as SSE.
func (h *Hub) HandleImageEvent(_ context.Context, payload string) {
	var ev ImageEvent
	if err := json.Unmarshal([]byte(payload), &ev); err != nil {
		h.logger.Warn("ignoring malformed image_events payload", "error", err)
		return
	}
	if ev.Type == "" {
		return
	}
	h.Broadcast(SSEEvent{
		Event: ev.Type,
		Data:  []byte(payload),
	})
}

// HandleImportEvent parses a PostgreSQL NOTIFY payload from ChannelImportEvents and broadcasts it as SSE.
func (h *Hub) HandleImportEvent(_ context.Context, payload string) {
	var ev ImportEvent
	if err := json.Unmarshal([]byte(payload), &ev); err != nil {
		h.logger.Warn("ignoring malformed import_events payload", "error", err)
		return
	}
	if ev.Type == "" {
		return
	}
	h.Broadcast(SSEEvent{
		Event: ev.Type,
		Data:  []byte(payload),
	})
}

// ClientCount reports the number of currently connected SSE subscribers.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs)
}

// Shutdown closes all active subscriber channels so streaming HTTP handlers exit promptly.
func (h *Hub) Shutdown(_ context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	h.closed = true
	for ch := range h.subs {
		delete(h.subs, ch)
		close(ch)
	}
	return nil
}
