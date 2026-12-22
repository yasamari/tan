package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var (
	_ Store      = (*LocalStorage)(nil)
	_ StagedFile = (*localStagedFile)(nil)
)

// LocalStorage atomically stores blobs under a configured base directory.
type LocalStorage struct {
	baseDir string
}

// NewLocalStorage initializes local blob storage under baseDir.
func NewLocalStorage(baseDir string) (*LocalStorage, error) {
	trimmed := strings.TrimSpace(baseDir)
	if trimmed == "" {
		return nil, errors.New("storage base directory must not be empty")
	}
	absDir, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return nil, fmt.Errorf("resolve storage dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(absDir, ".tmp"), 0o750); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}
	return &LocalStorage{baseDir: absDir}, nil
}

// SweepStaleStagingFiles removes leftover stage-* temporary files from prior interrupted uploads or variant builds.
func (s *LocalStorage) SweepStaleStagingFiles() int {
	tmpDir := filepath.Join(s.baseDir, ".tmp")
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "stage-") {
			continue
		}
		if err := os.Remove(filepath.Join(tmpDir, entry.Name())); err == nil {
			removed++
		}
	}
	return removed
}

// Stage creates a temporary file that can be written to and later atomically committed under a key.
func (s *LocalStorage) Stage() (StagedFile, error) {
	tmpDir := filepath.Join(s.baseDir, ".tmp")
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		return nil, fmt.Errorf("ensure staging dir: %w", err)
	}
	f, err := os.CreateTemp(tmpDir, "stage-*")
	if err != nil {
		return nil, fmt.Errorf("create staged file: %w", err)
	}
	return &localStagedFile{
		store: s,
		file:  f,
		path:  f.Name(),
	}, nil
}

// localStagedFile is a temporary file being prepared before atomic commit under a storage key.
type localStagedFile struct {
	store *LocalStorage
	file  *os.File
	path  string
	done  bool
}

// Write implements io.Writer against the staged temporary file.
func (f *localStagedFile) Write(p []byte) (int, error) {
	if f == nil || f.done || f.file == nil {
		return 0, errors.New("staged file is not writable")
	}
	return f.file.Write(p)
}

// Open opens a reader over the bytes written so far to the staged temporary file.
func (f *localStagedFile) Open() (io.ReadCloser, error) {
	if f == nil || f.done || f.path == "" {
		return nil, errors.New("staged file is not readable")
	}
	file, err := os.Open(f.path)
	if err != nil {
		return nil, fmt.Errorf("open staged file: %w", err)
	}
	return file, nil
}

// Commit validates, syncs, and atomically moves the staged file to key under the storage base directory.
func (f *localStagedFile) Commit(key string) (int64, error) {
	if f == nil || f.done {
		return 0, errors.New("staged file already finalized")
	}
	absTarget, err := f.store.resolvePath(key)
	if err != nil {
		f.Discard()
		return 0, err
	}

	f.done = true
	if f.file != nil {
		syncErr := f.file.Sync()
		closeErr := f.file.Close()
		f.file = nil
		if syncErr != nil {
			_ = os.Remove(f.path)
			return 0, fmt.Errorf("sync staged file: %w", syncErr)
		}
		if closeErr != nil {
			_ = os.Remove(f.path)
			return 0, fmt.Errorf("close staged file: %w", closeErr)
		}
	}

	info, err := os.Stat(f.path)
	if err != nil {
		_ = os.Remove(f.path)
		return 0, fmt.Errorf("stat staged file: %w", err)
	}
	if info.Size() <= 0 {
		_ = os.Remove(f.path)
		return 0, errors.New("staged file is empty")
	}

	if err := os.MkdirAll(filepath.Dir(absTarget), 0o750); err != nil {
		_ = os.Remove(f.path)
		return 0, fmt.Errorf("create shard dir: %w", err)
	}
	if err := os.Rename(f.path, absTarget); err != nil {
		_ = os.Remove(f.path)
		return 0, fmt.Errorf("commit stored file: %w", err)
	}
	return info.Size(), nil
}

// Discard closes and removes the staged temporary file if it has not been committed.
func (f *localStagedFile) Discard() {
	if f == nil || f.done {
		return
	}
	f.done = true
	if f.file != nil {
		_ = f.file.Close()
		f.file = nil
	}
	_ = os.Remove(f.path)
}

// resolvePath safely resolves a stored slash-separated key inside baseDir.
func (s *LocalStorage) resolvePath(key string) (string, error) {
	if key == "" || strings.HasPrefix(key, "/") || filepath.IsAbs(key) {
		return "", ErrInvalidStoragePath
	}
	cleaned := path.Clean(key)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", ErrInvalidStoragePath
	}
	absTarget := filepath.Join(s.baseDir, filepath.FromSlash(cleaned))
	rel, err := filepath.Rel(s.baseDir, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidStoragePath
	}
	return absTarget, nil
}

// Open opens the stored blob identified by key for reading.
func (s *LocalStorage) Open(key string) (io.ReadSeekCloser, error) {
	absTarget, err := s.resolvePath(key)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(absTarget)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrBlobNotFound, key)
		}
		return nil, fmt.Errorf("open stored blob %q: %w", key, err)
	}
	return file, nil
}

// Delete removes a stored blob by its key, ignoring missing files.
func (s *LocalStorage) Delete(key string) error {
	absTarget, err := s.resolvePath(key)
	if err != nil {
		return err
	}
	if err := os.Remove(absTarget); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
