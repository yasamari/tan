package media

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/storage"
)

const maxOriginalFilenameLen = 255

// UploadParams describes an authenticated image upload request.
type UploadParams struct {
	UserID           uuid.UUID
	OriginalFilename string
	Reader           io.Reader
}

// Service coordinates saving uploaded media files and persisting metadata.
type Service struct {
	repo           db.ImageRepository
	store          *storage.LocalStorage
	maxUploadBytes int64
}

// NewService constructs a media Service.
func NewService(repo db.ImageRepository, store *storage.LocalStorage, maxUploadBytes int64) *Service {
	return &Service{
		repo:           repo,
		store:          store,
		maxUploadBytes: maxUploadBytes,
	}
}

// Upload validates and atomically stores an original image under local storage,
// then persists its metadata row in PostgreSQL (cleaning up the stored file if persistence fails).
func (s *Service) Upload(ctx context.Context, params UploadParams) (*db.Image, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("generate image id: %w", err)
	}

	stored, err := s.store.SaveOriginal(id, params.Reader, s.maxUploadBytes)
	if err != nil {
		return nil, err
	}

	filename := sanitizeFilename(params.OriginalFilename, filepath.Ext(stored.RelativePath))
	img := &db.Image{
		ID:               id,
		UserID:           params.UserID,
		OriginalFilename: filename,
		StoragePath:      stored.RelativePath,
		MimeType:         stored.MimeType,
		SizeBytes:        stored.SizeBytes,
		SHA256:           stored.SHA256,
		Width:            stored.Width,
		Height:           stored.Height,
		CreatedAt:        time.Now().UTC(),
	}

	if err := s.repo.CreateImage(ctx, img); err != nil {
		_ = s.store.Delete(stored.RelativePath)
		return nil, fmt.Errorf("persist image metadata: %w", err)
	}

	return img, nil
}

func sanitizeFilename(raw, fallbackExt string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "untitled" + fallbackExt
	}
	// Strip both POSIX and Windows separators before taking Base.
	cleaned = strings.ReplaceAll(cleaned, "\\", "/")
	base := filepath.Base(cleaned)
	if base == "." || base == ".." || base == "/" || base == "" {
		return "untitled" + fallbackExt
	}
	if len(base) <= maxOriginalFilenameLen {
		return base
	}
	ext := filepath.Ext(base)
	if len(ext) > 16 {
		ext = ""
	}
	stemLimit := maxOriginalFilenameLen - len(ext)
	return base[:stemLimit] + ext
}
