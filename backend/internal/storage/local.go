package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/imaging"
)

var (
	ErrEmptyFile            = errors.New("uploaded file is empty")
	ErrFileTooLarge         = errors.New("uploaded file exceeds maximum allowed size")
	ErrUnsupportedMediaType = errors.New("unsupported image media type")
	ErrInvalidImage         = imaging.ErrInvalidImage
	ErrInvalidStoragePath   = errors.New("invalid storage path")
)

// StoredFile describes an original image saved to local storage.
type StoredFile struct {
	RelativePath string
	MimeType     string
	SizeBytes    int64
	SHA256       string
	Width        *int
	Height       *int
}

// LocalStorage saves and deletes original uploaded image files under a configured base directory.
type LocalStorage struct {
	baseDir string
}

// NewLocalStorage initializes local file storage under baseDir, creating directories if needed.
func NewLocalStorage(baseDir string) (*LocalStorage, error) {
	trimmed := strings.TrimSpace(baseDir)
	if trimmed == "" {
		return nil, errors.New("storage base directory must not be empty")
	}
	absDir, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return nil, fmt.Errorf("resolve storage dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(absDir, "originals", ".tmp"), 0o750); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(absDir, "variants", ".tmp"), 0o750); err != nil {
		return nil, fmt.Errorf("create variants directory: %w", err)
	}
	return &LocalStorage{baseDir: absDir}, nil
}

// BaseDir returns the resolved absolute storage base directory.
func (s *LocalStorage) BaseDir() string {
	return s.baseDir
}

// SaveOriginal sniffs the image type, enforces maxBytes, computes SHA-256 and dimensions,
// and atomically writes the original file under originals/<aa>/<bb>/<id><ext>.
func (s *LocalStorage) SaveOriginal(id uuid.UUID, r io.Reader, maxBytes int64) (*StoredFile, error) {
	if maxBytes <= 0 {
		return nil, errors.New("maxBytes must be positive")
	}

	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("read upload header: %w", err)
	}
	if n == 0 {
		return nil, ErrEmptyFile
	}
	head = head[:n]

	mimeType, ext, ok := imaging.DetectImage(head)
	if !ok {
		return nil, ErrUnsupportedMediaType
	}
	if int64(n) > maxBytes {
		return nil, ErrFileTooLarge
	}

	tmpDir := filepath.Join(s.baseDir, "originals", ".tmp")
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		return nil, fmt.Errorf("ensure temp dir: %w", err)
	}

	tmpFile, err := os.CreateTemp(tmpDir, "upload-*"+ext)
	if err != nil {
		return nil, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if tmpFile != nil {
			_ = tmpFile.Close()
		}
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	limited := io.LimitReader(io.MultiReader(bytes.NewReader(head), r), maxBytes+1)
	written, err := io.Copy(io.MultiWriter(tmpFile, hasher), limited)
	if err != nil {
		return nil, fmt.Errorf("write upload data: %w", err)
	}
	if written > maxBytes {
		return nil, ErrFileTooLarge
	}

	if err := tmpFile.Sync(); err != nil {
		return nil, fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		tmpFile = nil
		return nil, fmt.Errorf("close temp file: %w", err)
	}
	tmpFile = nil

	meta, err := imaging.InspectFile(tmpPath)
	if err != nil {
		return nil, err
	}
	width, height := meta.Width, meta.Height

	sumHex := hex.EncodeToString(hasher.Sum(nil))
	relPath := path.Join("originals", sumHex[0:2], sumHex[2:4], id.String()+ext)
	absTarget, err := s.ResolvePath(relPath)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(absTarget), 0o750); err != nil {
		return nil, fmt.Errorf("create shard dir: %w", err)
	}
	if err := os.Rename(tmpPath, absTarget); err != nil {
		return nil, fmt.Errorf("commit stored file: %w", err)
	}
	cleanupTmp = false

	return &StoredFile{
		RelativePath: relPath,
		MimeType:     mimeType,
		SizeBytes:    written,
		SHA256:       sumHex,
		Width:        &width,
		Height:       &height,
	}, nil
}

// SaveVariant executes writeFn against a temporary file in variants/.tmp, measures its size,
// and atomically commits it to variants/<kind>/<sha256[0:2]>/<sha256[2:4]>/<imageID><ext>.
func (s *LocalStorage) SaveVariant(
	kind, sha256Hex string,
	imageID uuid.UUID,
	ext string,
	writeFn func(tmpPath string) error,
) (relPath string, sizeBytes int64, err error) {
	if !isSafeKind(kind) {
		return "", 0, fmt.Errorf("invalid variant kind %q", kind)
	}
	if len(sha256Hex) < 4 {
		return "", 0, errors.New("sha256 digest must be at least 4 characters")
	}
	if ext == "" || !strings.HasPrefix(ext, ".") || strings.ContainsAny(ext, `/\`) {
		return "", 0, fmt.Errorf("invalid variant extension %q", ext)
	}
	if writeFn == nil {
		return "", 0, errors.New("writeFn must not be nil")
	}

	tmpDir := filepath.Join(s.baseDir, "variants", ".tmp")
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		return "", 0, fmt.Errorf("ensure variants temp dir: %w", err)
	}

	tmpFile, err := os.CreateTemp(tmpDir, kind+"-*"+ext)
	if err != nil {
		return "", 0, fmt.Errorf("create variant temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()

	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := writeFn(tmpPath); err != nil {
		return "", 0, err
	}

	info, err := os.Stat(tmpPath)
	if err != nil {
		return "", 0, fmt.Errorf("stat generated variant: %w", err)
	}
	if info.Size() <= 0 {
		return "", 0, errors.New("generated variant file is empty")
	}

	relPath = path.Join("variants", kind, sha256Hex[0:2], sha256Hex[2:4], imageID.String()+ext)
	absTarget, err := s.ResolvePath(relPath)
	if err != nil {
		return "", 0, err
	}
	if err := os.MkdirAll(filepath.Dir(absTarget), 0o750); err != nil {
		return "", 0, fmt.Errorf("create variant shard dir: %w", err)
	}
	if err := os.Rename(tmpPath, absTarget); err != nil {
		return "", 0, fmt.Errorf("commit variant file: %w", err)
	}
	cleanupTmp = false

	return relPath, info.Size(), nil
}

func isSafeKind(kind string) bool {
	if kind == "" {
		return false
	}
	for _, r := range kind {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}

// ResolvePath safely resolves a stored slash-separated relative path inside baseDir.
func (s *LocalStorage) ResolvePath(relativePath string) (string, error) {
	if relativePath == "" || strings.HasPrefix(relativePath, "/") || filepath.IsAbs(relativePath) {
		return "", ErrInvalidStoragePath
	}
	cleaned := path.Clean(relativePath)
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

// Delete removes a stored file by its relative path, ignoring missing files.
func (s *LocalStorage) Delete(relativePath string) error {
	absTarget, err := s.ResolvePath(relativePath)
	if err != nil {
		return err
	}
	if err := os.Remove(absTarget); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
