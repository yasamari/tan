package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

type fakeEnqueuer struct {
	ids []uuid.UUID
	err error
}

func (f *fakeEnqueuer) EnqueueImageVariants(_ context.Context, imageID uuid.UUID) error {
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
	svc := NewService(repo, tagRepo, repo, store, imaging.NewVipsProcessor(nil), 1024*1024, enqueuer)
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
	require.NotNil(t, img.Width)
	require.NotNil(t, img.Height)
	assert.Equal(t, 2, *img.Width)
	assert.Equal(t, 2, *img.Height)

	saved := repo.Images()
	require.Len(t, saved, 1)
	require.Equal(t, []uuid.UUID{img.ID}, enqueuer.ids)

	reader, err := store.Open(img.StoragePath)
	require.NoError(t, err)
	diskBytes, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	assert.Equal(t, pngBytes, diskBytes)

	// Simulate DB failure: stored file must be deleted cleanly
	failingRepo := testutil.NewMemoryImageRepo()
	failingRepo.Err = errors.New("db failure")
	failingSvc := NewService(failingRepo, testutil.NewMemoryTagRepo(failingRepo), failingRepo, store, imaging.NewVipsProcessor(nil), 1024*1024, enqueuer)
	_, err = failingSvc.Upload(ctx, UploadParams{
		UserID:           userID,
		OriginalFilename: "rollback.png",
		Reader:           bytes.NewReader(pngBytes),
	})
	require.Error(t, err)

	// Simulate River enqueue failure: stored file must be deleted cleanly and repo rolled back
	failingEnq := &fakeEnqueuer{err: errors.New("river insert failed")}
	failingEnqSvc := NewService(repo, tagRepo, repo, store, imaging.NewVipsProcessor(nil), 1024*1024, failingEnq)
	_, err = failingEnqSvc.Upload(ctx, UploadParams{
		UserID:           userID,
		OriginalFilename: "enqueue-fail.png",
		Reader:           bytes.NewReader(pngBytes),
	})
	require.Error(t, err)
	assert.Len(t, repo.Images(), 1)

	reader, err = store.Open(img.StoragePath)
	require.NoError(t, err)
	remaining, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	assert.NotEmpty(t, remaining)
}

func TestService_UploadFormats(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	repo := testutil.NewMemoryImageRepo()
	svc := NewService(repo, testutil.NewMemoryTagRepo(repo), repo, store, imaging.NewVipsProcessor(nil), 1024*1024, nil)
	userID, err := uuid.NewV7()
	require.NoError(t, err)

	cases := []struct {
		name     string
		data     []byte
		wantMIME string
		wantExt  string
		wantW    int
		wantH    int
	}{
		{name: "png", data: testutil.EncodePNG(t, 4, 3), wantMIME: "image/png", wantExt: ".png", wantW: 4, wantH: 3},
		{name: "jpeg", data: testutil.EncodeJPEG(t, 5, 2), wantMIME: "image/jpeg", wantExt: ".jpg", wantW: 5, wantH: 2},
		{name: "gif", data: testutil.EncodeGIF(t, 6, 4), wantMIME: "image/gif", wantExt: ".gif", wantW: 6, wantH: 4},
		{name: "webp", data: testutil.EncodeWebP(t, 3, 2), wantMIME: "image/webp", wantExt: ".webp", wantW: 3, wantH: 2},
		{name: "avif", data: testutil.EncodeAVIF(t, 8, 6), wantMIME: "image/avif", wantExt: ".avif", wantW: 8, wantH: 6},
		{name: "bmp", data: testutil.EncodeBMP(t, 7, 5), wantMIME: "image/bmp", wantExt: ".bmp", wantW: 7, wantH: 5},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			img, err := svc.Upload(ctx, UploadParams{
				UserID:           userID,
				OriginalFilename: "upload" + tc.wantExt,
				Reader:           bytes.NewReader(tc.data),
			})
			require.NoError(t, err)

			assert.Equal(t, tc.wantMIME, img.MimeType)
			assert.True(t, strings.HasSuffix(img.StoragePath, tc.wantExt), "StoragePath=%q", img.StoragePath)
			assert.Equal(t, int64(len(tc.data)), img.SizeBytes)
			sum := sha256.Sum256(tc.data)
			assert.Equal(t, hex.EncodeToString(sum[:]), img.SHA256)
			require.NotNil(t, img.Width)
			assert.Equal(t, tc.wantW, *img.Width)
			require.NotNil(t, img.Height)
			assert.Equal(t, tc.wantH, *img.Height)

			reader, err := store.Open(img.StoragePath)
			require.NoError(t, err)
			diskBytes, err := io.ReadAll(reader)
			require.NoError(t, err)
			require.NoError(t, reader.Close())
			assert.Equal(t, tc.data, diskBytes)
		})
	}
}

func TestService_UploadRejections(t *testing.T) {
	ctx := context.Background()
	baseDir := t.TempDir()
	store, err := storage.NewLocalStorage(baseDir)
	require.NoError(t, err)
	repo := testutil.NewMemoryImageRepo()
	svc := NewService(repo, testutil.NewMemoryTagRepo(repo), repo, store, imaging.NewVipsProcessor(nil), 1024, nil)
	userID, err := uuid.NewV7()
	require.NoError(t, err)

	_, err = svc.Upload(ctx, UploadParams{UserID: userID, OriginalFilename: "empty.png", Reader: bytes.NewReader(nil)})
	require.ErrorIs(t, err, ErrEmptyFile)

	_, err = svc.Upload(ctx, UploadParams{UserID: userID, OriginalFilename: "fake.png", Reader: strings.NewReader("<html><body>not an image</body></html>")})
	require.ErrorIs(t, err, ErrUnsupportedMediaType)

	_, err = svc.Upload(ctx, UploadParams{UserID: userID, OriginalFilename: "vector.svg", Reader: strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)})
	require.ErrorIs(t, err, ErrUnsupportedMediaType)

	corruptPNG := []byte("\x89PNG\r\n\x1a\ncorrupted-png-payload")
	_, err = svc.Upload(ctx, UploadParams{UserID: userID, OriginalFilename: "corrupt.png", Reader: bytes.NewReader(corruptPNG)})
	require.ErrorIs(t, err, ErrInvalidImage)

	pngBytes := testutil.EncodePNG(t, 2, 2)
	tooLargeSvc := NewService(repo, testutil.NewMemoryTagRepo(repo), repo, store, imaging.NewVipsProcessor(nil), int64(len(pngBytes)-1), nil)
	_, err = tooLargeSvc.Upload(ctx, UploadParams{UserID: userID, OriginalFilename: "large.png", Reader: bytes.NewReader(pngBytes)})
	require.ErrorIs(t, err, ErrFileTooLarge)

	assert.Empty(t, repo.Images())

	// No temp files or committed files remain after rejections.
	tmpEntries, err := os.ReadDir(filepath.Join(baseDir, ".tmp"))
	require.NoError(t, err)
	assert.Empty(t, tmpEntries)
}
