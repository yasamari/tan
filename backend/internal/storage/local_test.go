package storage_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func TestLocalStorage_SaveOriginalFormats(t *testing.T) {
	store, err := storage.NewLocalStorage(t.TempDir())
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
			id, err := uuid.NewV7()
			require.NoError(t, err)

			stored, err := store.SaveOriginal(id, bytes.NewReader(tc.data), 1024*1024)
			require.NoError(t, err)

			assert.Equal(t, tc.wantMIME, stored.MimeType)
			assert.True(t, strings.HasSuffix(stored.RelativePath, tc.wantExt), "RelativePath=%q", stored.RelativePath)
			assert.Equal(t, int64(len(tc.data)), stored.SizeBytes)

			sum := sha256.Sum256(tc.data)
			assert.Equal(t, hex.EncodeToString(sum[:]), stored.SHA256)

			require.NotNil(t, stored.Width)
			assert.Equal(t, tc.wantW, *stored.Width)
			require.NotNil(t, stored.Height)
			assert.Equal(t, tc.wantH, *stored.Height)

			absPath, err := store.ResolvePath(stored.RelativePath)
			require.NoError(t, err)
			diskBytes, err := os.ReadFile(absPath)
			require.NoError(t, err)
			assert.Equal(t, tc.data, diskBytes)
		})
	}
}

func TestLocalStorage_RejectionsAndTraversal(t *testing.T) {
	baseDir := t.TempDir()
	store, err := storage.NewLocalStorage(baseDir)
	require.NoError(t, err)

	id, err := uuid.NewV7()
	require.NoError(t, err)

	_, err = store.SaveOriginal(id, bytes.NewReader(nil), 1024)
	require.ErrorIs(t, err, storage.ErrEmptyFile)

	_, err = store.SaveOriginal(id, strings.NewReader("<html><body>not an image</body></html>"), 1024)
	require.ErrorIs(t, err, storage.ErrUnsupportedMediaType)

	_, err = store.SaveOriginal(id, strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 1024)
	require.ErrorIs(t, err, storage.ErrUnsupportedMediaType)

	pngBytes := testutil.EncodePNG(t, 2, 2)
	_, err = store.SaveOriginal(id, bytes.NewReader(pngBytes), int64(len(pngBytes)-1))
	require.ErrorIs(t, err, storage.ErrFileTooLarge)

	corruptPNG := []byte("\x89PNG\r\n\x1a\ncorrupted-png-payload")
	_, err = store.SaveOriginal(id, bytes.NewReader(corruptPNG), 1024)
	require.ErrorIs(t, err, storage.ErrInvalidImage)

	// Ensure no leftover temp files remain after errors
	tmpEntries, err := os.ReadDir(filepath.Join(baseDir, "originals", ".tmp"))
	require.NoError(t, err)
	assert.Empty(t, tmpEntries)

	// Path traversal checks
	for _, bad := range []string{"", "/etc/passwd", "../secret", "originals/../../etc/passwd"} {
		_, err := store.ResolvePath(bad)
		assert.ErrorIs(t, err, storage.ErrInvalidStoragePath)
		assert.ErrorIs(t, store.Delete(bad), storage.ErrInvalidStoragePath)
	}
}

func TestLocalStorage_SaveVariant(t *testing.T) {
	baseDir := t.TempDir()
	store, err := storage.NewLocalStorage(baseDir)
	require.NoError(t, err)

	id, err := uuid.NewV7()
	require.NoError(t, err)
	sha := strings.Repeat("ab", 32)
	payload1 := []byte("webp-variant-v1")
	payload2 := []byte("webp-variant-v2-updated")

	rel1, size1, err := store.SaveVariant("thumbnail", sha, id, ".webp", func(tmpPath string) error {
		return os.WriteFile(tmpPath, payload1, 0o640)
	})
	require.NoError(t, err)
	assert.Equal(t, int64(len(payload1)), size1)
	assert.Equal(t, "variants/thumbnail/ab/ab/"+id.String()+".webp", rel1)

	// Idempotent overwrite on retry
	rel2, size2, err := store.SaveVariant("thumbnail", sha, id, ".webp", func(tmpPath string) error {
		return os.WriteFile(tmpPath, payload2, 0o640)
	})
	require.NoError(t, err)
	assert.Equal(t, rel1, rel2)
	assert.Equal(t, int64(len(payload2)), size2)

	absPath, err := store.ResolvePath(rel2)
	require.NoError(t, err)
	diskData, err := os.ReadFile(absPath)
	require.NoError(t, err)
	assert.Equal(t, payload2, diskData)

	// Callback error cleans up temp file and leaves existing target intact
	_, _, err = store.SaveVariant("thumbnail", sha, id, ".webp", func(tmpPath string) error {
		_ = os.WriteFile(tmpPath, []byte("partial"), 0o640)
		return errors.New("encode failed")
	})
	require.Error(t, err)

	tmpEntries, err := os.ReadDir(filepath.Join(baseDir, "variants", ".tmp"))
	require.NoError(t, err)
	assert.Empty(t, tmpEntries)

	diskAfterErr, err := os.ReadFile(absPath)
	require.NoError(t, err)
	assert.Equal(t, payload2, diskAfterErr)
}
