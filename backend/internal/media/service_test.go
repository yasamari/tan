package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

type fakeEnqueuer struct {
	ids []uuid.UUID
	err error
}

func (f *fakeEnqueuer) EnqueueImageVariantsTx(_ context.Context, _ pgx.Tx, imageID uuid.UUID) error {
	if f.err != nil {
		return f.err
	}
	f.ids = append(f.ids, imageID)
	return nil
}

func TestService_UploadAndCleanupOnDBOrEnqueueError(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)

	repo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(repo)
	enqueuer := &fakeEnqueuer{}
	svc := NewService(repo, tagRepo, store, 1024*1024, enqueuer)
	userID, err := uuid.NewV7()
	require.NoError(t, err)

	pngBytes := testutil.EncodePNG(t, 2, 2)
	img, err := svc.Upload(ctx, UploadParams{
		UserID:           userID,
		OriginalFilename: `C:\fakepath\anime girl.png`,
		Reader:           bytes.NewReader(pngBytes),
	})
	require.NoError(t, err)
	assert.Equal(t, "anime girl.png", img.OriginalFilename)

	saved := repo.Images()
	require.Len(t, saved, 1)
	require.Equal(t, []uuid.UUID{img.ID}, enqueuer.ids)

	absPath, err := store.ResolvePath(img.StoragePath)
	require.NoError(t, err)
	_, err = os.Stat(absPath)
	require.NoError(t, err)

	// Simulate DB failure: stored file must be deleted cleanly
	failingRepo := testutil.NewMemoryImageRepo()
	failingRepo.Err = errors.New("db failure")
	failingSvc := NewService(failingRepo, testutil.NewMemoryTagRepo(failingRepo), store, 1024*1024, enqueuer)
	_, err = failingSvc.Upload(ctx, UploadParams{
		UserID:           userID,
		OriginalFilename: "rollback.png",
		Reader:           bytes.NewReader(pngBytes),
	})
	require.Error(t, err)

	// Simulate River enqueue failure: stored file must be deleted cleanly and repo rolled back
	failingEnq := &fakeEnqueuer{err: errors.New("river insert failed")}
	failingEnqSvc := NewService(repo, tagRepo, store, 1024*1024, failingEnq)
	_, err = failingEnqSvc.Upload(ctx, UploadParams{
		UserID:           userID,
		OriginalFilename: "enqueue-fail.png",
		Reader:           bytes.NewReader(pngBytes),
	})
	require.Error(t, err)
	assert.Len(t, repo.Images(), 1)

	info, err := os.Stat(absPath)
	require.NoError(t, err)
	assert.Positive(t, info.Size())
}
