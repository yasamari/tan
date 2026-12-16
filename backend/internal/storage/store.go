package storage

import (
	"errors"
	"io"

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

// Store abstracts persistence of original and derived image files.
type Store interface {
	BaseDir() string
	SaveOriginal(id uuid.UUID, r io.Reader, maxBytes int64) (*StoredFile, error)
	SaveVariant(kind, sha256Hex string, imageID uuid.UUID, ext string, writeFn func(tmpPath string) error) (relPath string, sizeBytes int64, err error)
	ResolvePath(relativePath string) (string, error)
	Delete(relativePath string) error
}
