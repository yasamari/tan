package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/yasamari/tan/backend/internal/auth"
	"github.com/yasamari/tan/backend/internal/events"
)

const sseKeepAliveInterval = 20 * time.Second

func newEventsHandler(
	authSvc AuthService,
	cookieName string,
	hub *events.Hub,
	logger *slog.Logger,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		cookie, err := r.Cookie(cookieName)
		if err != nil || cookie.Value == "" {
			writeProblem(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		if _, err := authSvc.Authenticate(r.Context(), cookie.Value); err != nil {
			if errors.Is(err, auth.ErrUnauthorized) {
				writeProblem(w, http.StatusUnauthorized, "Authentication required")
				return
			}
			logger.Error("failed to verify session for sse", "error", err)
			writeProblem(w, http.StatusInternalServerError, "Failed to verify session")
			return
		}

		flusher, ok := w.(http.Flusher)
		if !ok {
			writeProblem(w, http.StatusInternalServerError, "Streaming unsupported")
			return
		}

		// Clear the server-wide WriteTimeout so long-lived SSE streams stay open.
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Time{})

		ch, unsubscribe := hub.Subscribe()
		defer unsubscribe()

		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)

		if _, err := fmt.Fprint(w, "event: ready\ndata: {}\n\n"); err != nil {
			return
		}
		flusher.Flush()

		ticker := time.NewTicker(sseKeepAliveInterval)
		defer ticker.Stop()

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, open := <-ch:
				if !open {
					return
				}
				if ev.Event != "" {
					if _, err := fmt.Fprintf(w, "event: %s\n", ev.Event); err != nil {
						return
					}
				}
				if _, err := fmt.Fprintf(w, "data: %s\n\n", ev.Data); err != nil {
					return
				}
				flusher.Flush()
			case <-ticker.C:
				if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	})
}

func writeProblem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `{"title":%q,"status":%d,"detail":%q}`, http.StatusText(status), status, detail)
}
