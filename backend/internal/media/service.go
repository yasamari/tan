package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
)

const (
	maxOriginalFilenameLen = 255
	uploadSniffBytes       = 512
)

var (
	ErrEmptyFile            = errors.New("uploaded file is empty")
	ErrFileTooLarge         = errors.New("uploaded file exceeds maximum allowed size")
	ErrUnsupportedMediaType = errors.New("unsupported image media type")
	ErrInvalidImage         = imaging.ErrInvalidImage
)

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
	processor      imaging.Processor
	maxUploadBytes int64
	enqueuer       VariantJobEnqueuer
}

// NewService constructs a media Service.
func NewService(
	repo db.ImageRepository,
	tagRepo db.TagRepository,
	tx db.Transactor,
	store storage.Store,
	processor imaging.Processor,
	maxUploadBytes int64,
	enqueuer VariantJobEnqueuer,
) *Service {
	return &Service{
		repo:           repo,
		tagRepo:        tagRepo,
		tx:             tx,
		store:          store,
		processor:      processor,
		maxUploadBytes: maxUploadBytes,
		enqueuer:       enqueuer,
	}
}

// headCapture retains at most limit leading bytes written to it while accepting all input.
type headCapture struct {
	limit int
	buf   []byte
}

func (h *headCapture) Write(p []byte) (int, error) {
	if remaining := h.limit - len(h.buf); remaining > 0 {
		n := min(len(p), remaining)
		h.buf = append(h.buf, p[:n]...)
	}
	return len(p), nil
}

type storedOriginal struct {
	key       string
	mimeType  string
	sizeBytes int64
	sha256    string
	width     int
	height    int
}

// Upload validates and atomically stores an original image in the blob store,
// then persists its metadata row and variant generation job in PostgreSQL
// (cleaning up the stored blob if persistence or job enqueueing fails).
func (s *Service) Upload(ctx context.Context, params UploadParams) (*db.Image, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("generate image id: %w", err)
	}

	stored, err := s.ingestOriginal(id, params.Reader)
	if err != nil {
		return nil, err
	}

	filename := sanitizeFilename(params.OriginalFilename, filepath.Ext(stored.key))
	img := &db.Image{
		ID:               id,
		UserID:           params.UserID,
		OriginalFilename: filename,
		StoragePath:      stored.key,
		MimeType:         stored.mimeType,
		SizeBytes:        stored.sizeBytes,
		SHA256:           stored.sha256,
		Width:            &stored.width,
		Height:           &stored.height,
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
		_ = s.store.Delete(stored.key)
		return nil, fmt.Errorf("persist image metadata: %w", err)
	}

	return img, nil
}

func (s *Service) ingestOriginal(id uuid.UUID, r io.Reader) (*storedOriginal, error) {
	if s.maxUploadBytes <= 0 {
		return nil, errors.New("max upload bytes must be positive")
	}
	if s.processor == nil {
		return nil, errors.New("image processor unavailable")
	}

	staged, err := s.store.Stage()
	if err != nil {
		return nil, fmt.Errorf("stage upload: %w", err)
	}
	defer staged.Discard()

	hasher := sha256.New()
	head := &headCapture{limit: uploadSniffBytes}
	limited := io.LimitReader(r, s.maxUploadBytes+1)
	written, err := io.Copy(io.MultiWriter(staged, hasher, head), limited)
	if err != nil {
		return nil, fmt.Errorf("write upload data: %w", err)
	}
	if written == 0 {
		return nil, ErrEmptyFile
	}
	if written > s.maxUploadBytes {
		return nil, ErrFileTooLarge
	}

	mimeType, ext, ok := imaging.DetectImage(head.buf)
	if !ok {
		return nil, ErrUnsupportedMediaType
	}

	stagedReader, err := staged.Open()
	if err != nil {
		return nil, fmt.Errorf("open staged upload: %w", err)
	}
	meta, err := s.processor.Inspect(stagedReader)
	_ = stagedReader.Close()
	if err != nil {
		return nil, err
	}
	if meta.Width <= 0 || meta.Height <= 0 {
		return nil, fmt.Errorf("%w: invalid dimensions %dx%d", imaging.ErrInvalidImage, meta.Width, meta.Height)
	}

	sumHex := hex.EncodeToString(hasher.Sum(nil))
	key := originalStorageKey(sumHex, id, ext)
	sizeBytes, err := staged.Commit(key)
	if err != nil {
		return nil, fmt.Errorf("commit original: %w", err)
	}

	return &storedOriginal{
		key:       key,
		mimeType:  mimeType,
		sizeBytes: sizeBytes,
		sha256:    sumHex,
		width:     meta.Width,
		height:    meta.Height,
	}, nil
}

func originalStorageKey(sumHex string, id uuid.UUID, ext string) string {
	return path.Join("originals", sumHex[0:2], sumHex[2:4], id.String()+ext)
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
