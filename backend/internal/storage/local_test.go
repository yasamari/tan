package storage_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/storage"
)

func readAllFrom(t *testing.T, store storage.Store, key string) []byte {
	t.Helper()
	reader, err := store.Open(key)
	require.NoError(t, err)
	data, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	return data
}

func assertTmpEmpty(t *testing.T, baseDir string) {
	t.Helper()
	tmpEntries, err := os.ReadDir(filepath.Join(baseDir, ".tmp"))
	require.NoError(t, err)
	assert.Empty(t, tmpEntries)
}

func TestLocalStorage_StageCommitAndOpen(t *testing.T) {
	baseDir := t.TempDir()
	store, err := storage.NewLocalStorage(baseDir)
	require.NoError(t, err)

	payload := []byte("image-bytes")
	key := "originals/aa/bb/test.bin"

	staged, err := store.Stage()
	require.NoError(t, err)
	_, err = staged.Write(payload)
	require.NoError(t, err)

	// Staged content is readable before commit through the staged reader.
	stagedReader, err := staged.Open()
	require.NoError(t, err)
	stagedBytes, err := io.ReadAll(stagedReader)
	require.NoError(t, err)
	require.NoError(t, stagedReader.Close())
	assert.Equal(t, payload, stagedBytes)

	sizeBytes, err := staged.Commit(key)
	require.NoError(t, err)
	assert.Equal(t, int64(len(payload)), sizeBytes)

	assert.Equal(t, payload, readAllFrom(t, store, key))

	// Staged file is moved out of the temp directory.
	assertTmpEmpty(t, baseDir)
	_, err = staged.Open()
	require.Error(t, err)

	// Opening a missing key fails.
	_, err = store.Open("originals/aa/bb/missing.bin")
	assert.ErrorIs(t, err, storage.ErrBlobNotFound)
}

func TestLocalStorage_CommitOverwrite(t *testing.T) {
	baseDir := t.TempDir()
	store, err := storage.NewLocalStorage(baseDir)
	require.NoError(t, err)

	key := "variants/thumbnail/ab/ab/test.webp"
	payload1 := []byte("webp-variant-v1")
	payload2 := []byte("webp-variant-v2-updated")

	staged1, err := store.Stage()
	require.NoError(t, err)
	_, err = staged1.Write(payload1)
	require.NoError(t, err)
	size1, err := staged1.Commit(key)
	require.NoError(t, err)
	assert.Equal(t, int64(len(payload1)), size1)

	// Idempotent overwrite on retry.
	staged2, err := store.Stage()
	require.NoError(t, err)
	_, err = staged2.Write(payload2)
	require.NoError(t, err)
	size2, err := staged2.Commit(key)
	require.NoError(t, err)
	assert.Equal(t, int64(len(payload2)), size2)

	assert.Equal(t, payload2, readAllFrom(t, store, key))
}

func TestLocalStorage_DiscardAndErrors(t *testing.T) {
	baseDir := t.TempDir()
	store, err := storage.NewLocalStorage(baseDir)
	require.NoError(t, err)

	// Discard removes temp file.
	staged, err := store.Stage()
	require.NoError(t, err)
	_, err = staged.Write([]byte("partial"))
	require.NoError(t, err)
	staged.Discard()
	assertTmpEmpty(t, baseDir)
	// Discard is idempotent.
	staged.Discard()

	// Commit rejects empty files and cleans up.
	emptyStaged, err := store.Stage()
	require.NoError(t, err)
	_, err = emptyStaged.Commit("originals/empty")
	require.Error(t, err)
	assertTmpEmpty(t, baseDir)

	// Commit rejects path traversal and cleans up.
	badStaged, err := store.Stage()
	require.NoError(t, err)
	_, err = badStaged.Write([]byte("payload"))
	require.NoError(t, err)
	_, err = badStaged.Commit("../escape")
	require.ErrorIs(t, err, storage.ErrInvalidStoragePath)
	assertTmpEmpty(t, baseDir)

	// Commit is single-use.
	staged2, err := store.Stage()
	require.NoError(t, err)
	_, err = staged2.Write([]byte("payload"))
	require.NoError(t, err)
	_, err = staged2.Commit("originals/aa/bb/once.bin")
	require.NoError(t, err)
	_, err = staged2.Commit("originals/aa/bb/twice.bin")
	require.Error(t, err)

	// Delete ignores missing files.
	require.NoError(t, store.Delete("originals/aa/bb/once.bin"))
	require.NoError(t, store.Delete("originals/aa/bb/once.bin"))

	assertTmpEmpty(t, baseDir)

	for _, bad := range []string{"", "/etc/passwd", "../secret", "originals/../../etc/passwd"} {
		assert.ErrorIs(t, store.Delete(bad), storage.ErrInvalidStoragePath)
		_, err := store.Open(bad)
		assert.ErrorIs(t, err, storage.ErrInvalidStoragePath)
	}

	// Delete surfaces unexpected filesystem errors.
	dirAsFile := filepath.Join(baseDir, "originals", "dir-as-file")
	require.NoError(t, os.MkdirAll(dirAsFile, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dirAsFile, "child"), []byte("x"), 0o600))
	err = store.Delete("originals/dir-as-file")
	require.Error(t, err)
	assert.False(t, errors.Is(err, storage.ErrInvalidStoragePath))
}

func TestLocalStorage_SweepStaleStagingFiles(t *testing.T) {
	baseDir := t.TempDir()
	store, err := storage.NewLocalStorage(baseDir)
	require.NoError(t, err)

	tmpDir := filepath.Join(baseDir, ".tmp")
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "stage-leftover-1"), []byte("a"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "stage-leftover-2"), []byte("b"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "unrelated-file"), []byte("c"), 0o600))

	removed := store.SweepStaleStagingFiles()
	assert.Equal(t, 2, removed)

	entries, err := os.ReadDir(tmpDir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "unrelated-file", entries[0].Name())
}
