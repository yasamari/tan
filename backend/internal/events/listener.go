package events

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/samber/do/v2"
)

var _ do.ShutdownerWithContextAndError = (*Listener)(nil)

// Handler receives a PostgreSQL NOTIFY payload for a subscribed channel.
type Handler func(ctx context.Context, payload string)

// ConnectHook is called after each initial LISTEN connection or reconnect succeeds.
type ConnectHook func(ctx context.Context)

// Listener maintains a single dedicated PostgreSQL connection for LISTEN/NOTIFY
// and fans incoming notifications out to channel-specific handlers.
type Listener struct {
	pool   *pgxpool.Pool
	logger *slog.Logger

	mu           sync.RWMutex
	handlers     map[string][]Handler
	connectHooks []ConnectHook

	lifeMu sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewListener constructs a Listener backed by pool.
func NewListener(pool *pgxpool.Pool, logger *slog.Logger) *Listener {
	if logger == nil {
		logger = slog.Default()
	}
	return &Listener{
		pool:     pool,
		logger:   logger,
		handlers: make(map[string][]Handler),
	}
}

// Subscribe registers a handler for notifications on channel.
// Channels should be subscribed before calling Start.
func (l *Listener) Subscribe(channel string, fn Handler) {
	if channel == "" || fn == nil {
		return
	}
	l.mu.Lock()
	l.handlers[channel] = append(l.handlers[channel], fn)
	l.mu.Unlock()
}

// OnConnect registers a hook invoked after every successful LISTEN (re)connection.
func (l *Listener) OnConnect(fn ConnectHook) {
	if fn == nil {
		return
	}
	l.mu.Lock()
	l.connectHooks = append(l.connectHooks, fn)
	l.mu.Unlock()
}

// Start launches the background LISTEN loop if a pool is configured and subscribed channels exist.
func (l *Listener) Start(ctx context.Context) error {
	if l.pool == nil {
		return nil
	}
	l.lifeMu.Lock()
	defer l.lifeMu.Unlock()
	if l.cancel != nil {
		return nil
	}
	if len(l.channels()) == 0 {
		return nil
	}

	listenCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	l.cancel = cancel
	l.done = done
	go l.run(listenCtx, done)
	return nil
}

// Shutdown stops the background LISTEN goroutine if running.
func (l *Listener) Shutdown(ctx context.Context) error {
	l.lifeMu.Lock()
	cancel := l.cancel
	done := l.done
	l.cancel = nil
	l.done = nil
	l.lifeMu.Unlock()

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

func (l *Listener) channels() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]string, 0, len(l.handlers))
	for ch := range l.handlers {
		out = append(out, ch)
	}
	sort.Strings(out)
	return out
}

func (l *Listener) run(ctx context.Context, done chan struct{}) {
	defer close(done)

	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		err := l.listenOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			l.logger.Warn("postgres event listener disconnected, reconnecting", "error", err, "backoff", backoff.String())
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

func (l *Listener) listenOnce(ctx context.Context) error {
	channels := l.channels()
	if len(channels) == 0 {
		return nil
	}

	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire listen connection: %w", err)
	}
	defer conn.Release()

	for _, ch := range channels {
		ident := pgx.Identifier{ch}.Sanitize()
		if _, err := conn.Exec(ctx, "LISTEN "+ident); err != nil {
			return fmt.Errorf("listen %s: %w", ch, err)
		}
	}

	l.logger.Info("postgres event listener connected", "channels", channels)
	l.runConnectHooks(ctx)

	for {
		note, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return err
		}
		l.dispatch(ctx, note.Channel, note.Payload)
	}
}

func (l *Listener) runConnectHooks(ctx context.Context) {
	l.mu.RLock()
	hooks := append([]ConnectHook(nil), l.connectHooks...)
	l.mu.RUnlock()

	for _, fn := range hooks {
		if ctx.Err() != nil {
			return
		}
		fn(ctx)
	}
}

func (l *Listener) dispatch(ctx context.Context, channel, payload string) {
	l.mu.RLock()
	fns := append([]Handler(nil), l.handlers[channel]...)
	l.mu.RUnlock()

	for _, fn := range fns {
		fn(ctx, payload)
	}
}
