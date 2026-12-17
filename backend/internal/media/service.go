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

// VariantJobEnqueuer enqueues background variant generation jobs, participating in any active context transaction.
type VariantJobEnqueuer interface {
	EnqueueImageVariants(ctx context.Context, imageID uuid.UUID) error
}

// UploadParams describes an authenticated image upload request.
type UploadParams struct {
	UserID           uuid.UUID
	OriginalFilename string
	Reader           io.Reader
}

// Service coordinates saving uploaded media files, library queries, and tag/metadata management.
type Service struct {
	repo           db.ImageRepository
	tagRepo        db.TagRepository
	tx             db.Transactor
	store          storage.Store
	maxUploadBytes int64
	enqueuer       VariantJobEnqueuer
}

// NewService constructs a media Service.
func NewService(
	repo db.ImageRepository,
	tagRepo db.TagRepository,
	tx db.Transactor,
	store storage.Store,
	maxUploadBytes int64,
	enqueuer VariantJobEnqueuer,
) *Service {
	return &Service{
		repo:           repo,
		tagRepo:        tagRepo,
		tx:             tx,
		store:          store,
		maxUploadBytes: maxUploadBytes,
		enqueuer:       enqueuer,
	}
}

// Upload validates and atomically stores an original image under local storage,
// then persists its metadata row and variant generation job in PostgreSQL
// (cleaning up the stored file if persistence or job enqueueing fails).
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

	if s.enqueuer != nil && s.tx != nil {
		err = s.tx.RunInTx(ctx, func(ctx context.Context) error {
			if err := s.repo.CreateImage(ctx, img); err != nil {
				return err
			}
			return s.enqueuer.EnqueueImageVariants(ctx, img.ID)
		})
	} else {
		err = s.repo.CreateImage(ctx, img)
		if err == nil && s.enqueuer != nil {
			err = s.enqueuer.EnqueueImageVariants(ctx, img.ID)
		}
	}
	if err != nil {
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
