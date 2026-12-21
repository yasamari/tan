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
	"github.com/yasamari/tan/backend/internal/events"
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

// UploadParams describes an image upload request.
type UploadParams struct {
	OriginalFilename string
	Reader           io.Reader
}

// ImageService coordinates image upload, retrieval, deletion, and per-image tag edits.
type ImageService struct {
	repo           db.ImageRepository
	tagRepo        db.TagRepository
	tx             db.Transactor
	store          storage.Store
	processor      imaging.Processor
	maxUploadBytes func() int64
	enqueuer       VariantJobEnqueuer
	notifier       events.Notifier
}

// SetNotifier attaches an optional PostgreSQL event notifier for upload lifecycle events.
func (s *ImageService) SetNotifier(notifier events.Notifier) {
	s.notifier = notifier
}

// NewImageService constructs an ImageService.
func NewImageService(
	repo db.ImageRepository,
	tagRepo db.TagRepository,
	tx db.Transactor,
	store storage.Store,
	processor imaging.Processor,
	maxUploadBytes func() int64,
	enqueuer VariantJobEnqueuer,
) *ImageService {
	return &ImageService{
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
func (s *ImageService) Upload(ctx context.Context, params UploadParams) (*Image, error) {
	if s.tx == nil {
		return nil, errors.New("transactor is unavailable")
	}
	if s.enqueuer == nil {
		return nil, errors.New("variant job enqueuer is unavailable")
	}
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
		OriginalFilename: filename,
		StoragePath:      stored.key,
		MimeType:         stored.mimeType,
		SizeBytes:        stored.sizeBytes,
		SHA256:           stored.sha256,
		Width:            &stored.width,
		Height:           &stored.height,
		CreatedAt:        time.Now().UTC(),
	}

	err = s.tx.RunInTx(ctx, func(ctx context.Context) error {
		if err := s.repo.CreateImage(ctx, img); err != nil {
			return err
		}
		if err := s.enqueuer.EnqueueImageVariants(ctx, img.ID); err != nil {
			return err
		}
		if s.notifier != nil {
			if err := s.notifier.NotifyImageEvent(ctx, events.ImageEvent{
				Type:      events.EventImageUploaded,
				ImageID:   img.ID,
				Filename:  img.OriginalFilename,
				Timestamp: img.CreatedAt,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		_ = s.store.Delete(stored.key)
		return nil, fmt.Errorf("persist image metadata: %w", err)
	}

	out := toImage(img)
	return &out, nil
}

func (s *ImageService) ingestOriginal(id uuid.UUID, r io.Reader) (*storedOriginal, error) {
	if s.maxUploadBytes == nil {
		return nil, errors.New("max upload bytes provider is unavailable")
	}
	maxBytes := s.maxUploadBytes()
	if maxBytes <= 0 {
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
	limited := io.LimitReader(r, maxBytes+1)
	written, err := io.Copy(io.MultiWriter(staged, hasher, head), limited)
	if err != nil {
		return nil, fmt.Errorf("write upload data: %w", err)
	}
	if written == 0 {
		return nil, ErrEmptyFile
	}
	if written > maxBytes {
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
	stem := strings.TrimSuffix(base, ext)
	return truncateUTF8Bytes(stem, stemLimit) + ext
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	prev := 0
	for i := range s {
		if i > maxBytes {
			return s[:prev]
		}
		prev = i
	}
	return s[:prev]
}

// GetImageDetail loads complete artwork metadata, variants, and tags.
func (s *ImageService) GetImageDetail(ctx context.Context, imageID uuid.UUID) (*ImageDetail, error) {
	rec, err := s.repo.GetImageDetail(ctx, imageID)
	if err != nil {
		return nil, mapNotFoundDirect(err)
	}

	tags, err := s.tagRepo.ListImageTags(ctx, imageID)
	if err != nil {
		return nil, fmt.Errorf("list image tags: %w", err)
	}
	hasEmbedding, err := s.tagRepo.HasImageEmbedding(ctx, imageID)
	if err != nil {
		return nil, fmt.Errorf("check image embedding: %w", err)
	}
	if tags == nil {
		tags = []db.ImageTagWithDetails{}
	}
	variants := make([]ImageVariant, 0, len(rec.Variants))
	for _, v := range rec.Variants {
		variants = append(variants, ImageVariant{
			ID:        v.ID,
			Kind:      v.Kind,
			MimeType:  v.MimeType,
			SizeBytes: v.SizeBytes,
			Width:     v.Width,
			Height:    v.Height,
			UpdatedAt: v.UpdatedAt,
		})
	}
	return &ImageDetail{
		Image:        toImage(&rec.Image),
		Variants:     variants,
		Tags:         toImageTags(tags),
		HasEmbedding: hasEmbedding,
	}, nil
}

// OpenImageFile opens the requested variant (thumbnail, preview, or original), falling back to the
// original image if a requested derivative has not been generated yet.
func (s *ImageService) OpenImageFile(ctx context.Context, imageID uuid.UUID, variantKind string) (*OpenedImageFile, error) {
	if variantKind == "" {
		variantKind = db.VariantKindPreview
	}
	switch variantKind {
	case db.VariantKindThumbnail, db.VariantKindPreview, VariantOriginal:
	default:
		return nil, fmt.Errorf("%w: %s", ErrInvalidVariant, variantKind)
	}

	img, err := s.repo.GetImageByID(ctx, imageID)
	if err != nil {
		return nil, mapNotFoundDirect(err)
	}

	isFallback := false
	if variantKind != VariantOriginal {
		variant, err := s.repo.GetImageVariant(ctx, imageID, variantKind)
		switch {
		case err == nil:
			reader, openErr := s.store.Open(variant.StoragePath)
			if openErr == nil {
				modTime := variant.UpdatedAt.UTC()
				if modTime.IsZero() {
					modTime = img.CreatedAt.UTC()
				}
				return &OpenedImageFile{
					Reader:   reader,
					MimeType: variant.MimeType,
					Filename: replaceExtension(img.OriginalFilename, ".webp"),
					ETag:     fmt.Sprintf(`"%s-%s-%d"`, img.SHA256, variantKind, modTime.UnixNano()),
					ModTime:  modTime,
				}, nil
			}
			if !errors.Is(openErr, storage.ErrBlobNotFound) {
				return nil, fmt.Errorf("open %s variant for %s: %w", variantKind, imageID, openErr)
			}
		case errors.Is(err, db.ErrNotFound):
			// The variant has not been generated yet; fall back to the original.
		default:
			return nil, err
		}
		isFallback = true
	}

	reader, err := s.store.Open(img.StoragePath)
	if err != nil {
		if errors.Is(err, storage.ErrBlobNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("open image file: %w", err)
	}

	modTime := img.CreatedAt.UTC()
	etag := fmt.Sprintf(`"%s-original"`, img.SHA256)
	if isFallback {
		etag = fmt.Sprintf(`"%s-fallback-%s"`, img.SHA256, variantKind)
	}

	return &OpenedImageFile{
		Reader:     reader,
		MimeType:   img.MimeType,
		Filename:   img.OriginalFilename,
		ETag:       etag,
		ModTime:    modTime,
		IsFallback: isFallback,
		IsOriginal: variantKind == VariantOriginal,
	}, nil
}

// DeleteImage soft-deletes an image by moving it to the trash (sets deleted_at = NOW()).
func (s *ImageService) DeleteImage(ctx context.Context, imageID uuid.UUID) error {
	if err := s.repo.TrashImage(ctx, imageID); err != nil {
		return mapNotFoundDirect(err)
	}
	return nil
}

// RestoreImage restores a trashed image back to the active library.
func (s *ImageService) RestoreImage(ctx context.Context, imageID uuid.UUID) error {
	if err := s.repo.RestoreImage(ctx, imageID); err != nil {
		return mapNotFoundDirect(err)
	}
	return nil
}

// PermanentlyDeleteImage deletes a trashed image's DB record and best-effort deletes files on disk.
func (s *ImageService) PermanentlyDeleteImage(ctx context.Context, imageID uuid.UUID) error {
	img, err := s.repo.GetImageByID(ctx, imageID)
	if err != nil {
		return mapNotFoundDirect(err)
	}
	if img.DeletedAt == nil {
		return ErrNotFound
	}

	variants, err := s.repo.ListImageVariants(ctx, imageID)
	if err != nil {
		return fmt.Errorf("list variants before permanent delete: %w", err)
	}

	if err := s.repo.DeleteTrashedImage(ctx, imageID); err != nil {
		return mapNotFoundDirect(err)
	}

	_ = s.store.Delete(img.StoragePath)
	for _, v := range variants {
		_ = s.store.Delete(v.StoragePath)
	}
	return nil
}

// EmptyTrash permanently deletes all trashed images from the DB and best-effort deletes files on disk.
func (s *ImageService) EmptyTrash(ctx context.Context) (int64, error) {
	deletedCount, paths, err := s.repo.EmptyTrash(ctx)
	if err != nil {
		return 0, err
	}
	for _, p := range paths {
		_ = s.store.Delete(p)
	}
	return deletedCount, nil
}

// AddImageTag attaches a manual tag to an image and returns the updated active tag list.
func replaceExtension(filename, newExt string) string {
	ext := filepath.Ext(filename)
	if ext == "" {
		return filename + newExt
	}
	return strings.TrimSuffix(filename, ext) + newExt
}
