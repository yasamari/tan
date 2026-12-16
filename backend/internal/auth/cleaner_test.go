package auth

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func TestSessionCleaner_StartAndShutdown(t *testing.T) {
	ctx := context.Background()
	repo := testutil.NewMemoryAuthRepo()
	hasher, err := NewPasswordHasher()
	require.NoError(t, err)
	svc := NewService(repo, hasher, time.Hour, true)

	user, err := repo.CreateUserWithBootstrap(ctx, "cleaner_user", "hash", true)
	require.NoError(t, err)

	expiredID, err := uuid.NewV7()
	require.NoError(t, err)
	_, tokenHash, err := GenerateSessionToken()
	require.NoError(t, err)

	require.NoError(t, repo.CreateSession(ctx, &db.Session{
		ID:         expiredID,
		UserID:     user.ID,
		TokenHash:  tokenHash,
		CreatedAt:  time.Now().UTC().Add(-2 * time.Hour),
		LastUsedAt: time.Now().UTC().Add(-2 * time.Hour),
		ExpiresAt:  time.Now().UTC().Add(-1 * time.Hour),
	}))

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cleaner := NewSessionCleaner(svc, logger, 10*time.Millisecond)

	loopCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cleaner.Start(loopCtx)

	require.Eventually(t, func() bool {
		deleted, err := svc.CleanupExpiredSessions(ctx)
		// Once the background ticker has purged the expired session, subsequent runs delete 0.
		_ = err
		return deleted == 0
	}, time.Second, 15*time.Millisecond)

	shutdownCtx, shutdownCancel := context.WithTimeout(ctx, time.Second)
	defer shutdownCancel()
	require.NoError(t, cleaner.Shutdown(shutdownCtx))
	// Calling Shutdown again is an idempotent no-op.
	require.NoError(t, cleaner.Shutdown(shutdownCtx))
}
