package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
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
	ErrDuplicateImage       = errors.New("image already exists for post page")
)

// VariantJobEnqueuer enqueues background variant generation jobs, participating in any active context transaction.
type VariantJobEnqueuer interface {
	EnqueueImageVariants(ctx context.Context, imageID uuid.UUID) error
}

// ValidationJobEnqueuer enqueues pre-stage validation/classification jobs (used on restore of auto-rejected images).
type ValidationJobEnqueuer interface {
	EnqueueValidateImage(ctx context.Context, imageID uuid.UUID, enqueueTagging bool) error
}

// TaggerJobEnqueuer enqueues per-image Danbooru tagging and embedding extraction jobs.
type TaggerJobEnqueuer interface {
	EnqueueTagImage(ctx context.Context, imageID uuid.UUID) error
}

// ArchiveRecorder persists gallery-dl download archive entries inside the active transaction.
type ArchiveRecorder interface {
	RecordArchiveEntry(ctx context.Context, entry string) error
}

// UploadParams describes an image upload request.
type UploadParams struct {
	OriginalFilename string
	Reader           io.Reader
}

// IngestImportedParams describes an image imported via gallery-dl along with optional post/author/source metadata.
type IngestImportedParams struct {
	OriginalFilename   string
	Reader             io.Reader
	Author             *db.Author
	PreferredArtistTag string
	Post               *db.Post
	PageIndex          *int
	SourceMediaURL     *string
	ImportRunID        *uuid.UUID
	ImportSourceID     *uuid.UUID
	EnableRealCls      *bool
	ArchiveKey         string
	MetadataTags       []db.PredictedTagInput
}

// ImageService coordinates image upload, retrieval, deletion, and per-image tag edits.
type ImageService struct {
	repo               db.ImageRepository
	tagRepo            db.TagRepository
	postRepo           db.PostRepository
	validationRepo     db.ValidationRepository
	archiveRecorder    ArchiveRecorder
	tx                 db.Transactor
	store              storage.Store
	processor          imaging.Processor
	maxUploadBytes     func() int64
	enqueuer           VariantJobEnqueuer
	validationEnqueuer ValidationJobEnqueuer
	tagEnqueuer        TaggerJobEnqueuer
	notifier           events.Notifier
	logger             *slog.Logger
}

// SetNotifier attaches an optional PostgreSQL event notifier for upload lifecycle events.
func (s *ImageService) SetNotifier(notifier events.Notifier) {
	s.notifier = notifier
}

// SetPostRepository attaches a PostRepository used for persisting and loading imported post/author metadata.
func (s *ImageService) SetPostRepository(postRepo db.PostRepository) {
	s.postRepo = postRepo
}

// SetValidationRepository attaches a ValidationRepository used for loading pre-stage validation details.
func (s *ImageService) SetValidationRepository(validationRepo db.ValidationRepository) {
	s.validationRepo = validationRepo
}

// SetArchiveRecorder attaches an ArchiveRecorder used to atomically commit gallery-dl archive keys.
func (s *ImageService) SetArchiveRecorder(recorder ArchiveRecorder) {
	s.archiveRecorder = recorder
}

// SetLogger attaches a structured logger for blob cleanup warnings.
func (s *ImageService) SetLogger(logger *slog.Logger) {
	if logger != nil {
		s.logger = logger
	}
}

// SetValidationEnqueuer attaches a ValidationJobEnqueuer used to resume processing after restoring auto-rejected images.
func (s *ImageService) SetValidationEnqueuer(enqueuer ValidationJobEnqueuer) {
	s.validationEnqueuer = enqueuer
}

// SetTaggerEnqueuer attaches a TaggerJobEnqueuer used for on-demand batch re-tagging.
func (s *ImageService) SetTaggerEnqueuer(enqueuer TaggerJobEnqueuer) {
	s.tagEnqueuer = enqueuer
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
		logger:         slog.Default(),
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

type stagedOriginal struct {
	staged    storage.StagedFile
	key       string
	mimeType  string
	sizeBytes int64
	sha256    string
	width     int
	height    int
	ext       string
}

// Upload validates and content-addresses an original image by SHA-256.
// If an identical SHA-256 image already exists, it reuses the existing record (restoring it if in trash)
// without duplicating the blob on disk.
func (s *ImageService) Upload(ctx context.Context, params UploadParams) (*Image, error) {
	if s.tx == nil {
		return nil, errors.New("transactor is unavailable")
	}
	if s.enqueuer == nil {
		return nil, errors.New("variant job enqueuer is unavailable")
	}

	staged, err := s.stageOriginal(params.Reader)
	if err != nil {
		return nil, err
	}
	defer staged.staged.Discard()

	var resultImg *db.Image
	committedNewBlob := false

	err = s.tx.RunInTx(ctx, func(ctx context.Context) error {
		existing, lookupErr := s.repo.GetImageBySHA256(ctx, staged.sha256)
		if lookupErr == nil && existing != nil {
			if existing.DeletedAt != nil {
				prevReason, restoreErr := s.repo.RestoreImageWithReason(ctx, existing.ID)
				if restoreErr != nil {
					return restoreErr
				}
				existing.DeletedAt = nil
				existing.DeletedReason = nil
				wasAutoRejected := prevReason == db.DeletedReasonValidationReal ||
					prevReason == db.DeletedReasonValidationNotPainting
				if wasAutoRejected && s.validationEnqueuer != nil {
					if err := s.validationEnqueuer.EnqueueValidateImage(ctx, existing.ID, true); err != nil {
						return err
					}
				}
			}
			resultImg = existing
			return nil
		}
		if lookupErr != nil && !errors.Is(lookupErr, db.ErrNotFound) {
			return lookupErr
		}

		id, idErr := uuid.NewV7()
		if idErr != nil {
			return fmt.Errorf("generate image id: %w", idErr)
		}
		sizeBytes, commitErr := staged.staged.Commit(staged.key)
		if commitErr != nil {
			return fmt.Errorf("commit original: %w", commitErr)
		}
		committedNewBlob = true

		filename := sanitizeFilename(params.OriginalFilename, staged.ext)
		img := &db.Image{
			ID:               id,
			OriginalFilename: filename,
			StoragePath:      staged.key,
			MimeType:         staged.mimeType,
			SizeBytes:        sizeBytes,
			SHA256:           staged.sha256,
			Width:            &staged.width,
			Height:           &staged.height,
			CreatedAt:        time.Now().UTC(),
		}
		if err := s.repo.CreateImage(ctx, img); err != nil {
			return err
		}
		if err := s.enqueuer.EnqueueImageVariants(ctx, img.ID); err != nil {
			return err
		}
		if s.notifier != nil {
			if err := s.notifier.NotifyImageEvent(ctx, events.ImageEvent{
				Type:        events.EventImageUploaded,
				ImageID:     img.ID,
				ImportRunID: img.ImportRunID,
				Filename:    img.OriginalFilename,
				Timestamp:   img.CreatedAt,
			}); err != nil {
				return err
			}
		}
		resultImg = img
		return nil
	})
	if err != nil {
		if committedNewBlob {
			_ = s.store.Delete(staged.key)
		}
		return nil, fmt.Errorf("persist image metadata: %w", err)
	}

	out := toImage(resultImg)
	return &out, nil
}

// IngestImported validates and content-addresses an image downloaded by gallery-dl.
// When an identical SHA-256 already exists, no duplicate file/image row is created: instead,
// the new post/author/metadata tags and archive key are linked to the existing image atomically
// and ErrDuplicateImage is returned so callers count it as skipped/merged.
func (s *ImageService) IngestImported(ctx context.Context, params IngestImportedParams) (*Image, error) {
	if s.tx == nil {
		return nil, errors.New("transactor is unavailable")
	}
	if s.enqueuer == nil {
		return nil, errors.New("variant job enqueuer is unavailable")
	}

	staged, err := s.stageOriginal(params.Reader)
	if err != nil {
		return nil, err
	}
	defer staged.staged.Discard()

	var resultImg *db.Image
	isDuplicate := false
	committedNewBlob := false

	err = s.tx.RunInTx(ctx, func(ctx context.Context) error {
		var canonicalAuthorTagID *int64
		if params.Author != nil && s.postRepo != nil {
			savedAuthor, authorErr := s.postRepo.UpsertAuthor(ctx, params.Author, params.PreferredArtistTag)
			if authorErr != nil {
				return authorErr
			}
			if params.Post != nil {
				aid := savedAuthor.ID
				params.Post.AuthorID = &aid
			}
			canonicalAuthorTagID = savedAuthor.TagID
		}

		var savedPostID *uuid.UUID
		if params.Post != nil && s.postRepo != nil {
			if params.Post.ID == uuid.Nil {
				pid, pidErr := uuid.NewV7()
				if pidErr != nil {
					return fmt.Errorf("generate post id: %w", pidErr)
				}
				params.Post.ID = pid
			}
			savedPost, postErr := s.postRepo.UpsertPost(ctx, params.Post)
			if postErr != nil {
				return postErr
			}
			pid := savedPost.ID
			savedPostID = &pid
		}

		pageIdx := 0
		if params.PageIndex != nil && *params.PageIndex >= 0 {
			pageIdx = *params.PageIndex
		}

		metaTags := make([]db.PredictedTagInput, 0, len(params.MetadataTags)+1)
		if canonicalAuthorTagID != nil && *canonicalAuthorTagID > 0 {
			metaTags = append(metaTags, db.PredictedTagInput{TagID: *canonicalAuthorTagID})
			for _, mt := range params.MetadataTags {
				if mt.Category == db.TagCategoryArtist {
					continue
				}
				metaTags = append(metaTags, mt)
			}
		} else {
			metaTags = append(metaTags, params.MetadataTags...)
		}

		// 1. Check content-addressed SHA-256 match first: merge source post + author tags onto existing image.
		existing, lookupErr := s.repo.GetImageBySHA256(ctx, staged.sha256)
		if lookupErr == nil && existing != nil {
			if savedPostID != nil && s.postRepo != nil {
				if err := s.postRepo.LinkImagePost(ctx, &db.ImagePostLink{
					ImageID:        existing.ID,
					PostID:         *savedPostID,
					PageIndex:      pageIdx,
					SourceMediaURL: params.SourceMediaURL,
				}); err != nil {
					return err
				}
			}
			if existing.DeletedAt == nil && len(metaTags) > 0 && s.tagRepo != nil {
				if err := s.tagRepo.AddSourceTags(ctx, existing.ID, db.TagSourceMetadata, metaTags); err != nil {
					return err
				}
			}
			if params.ArchiveKey != "" && s.archiveRecorder != nil {
				if err := s.archiveRecorder.RecordArchiveEntry(ctx, params.ArchiveKey); err != nil {
					return err
				}
			}
			resultImg = existing
			isDuplicate = true
			return nil
		}
		if lookupErr != nil && !errors.Is(lookupErr, db.ErrNotFound) {
			return lookupErr
		}

		// 2. Also prevent duplicate (post_id, page_index) even if re-encoded with different bytes.
		if savedPostID != nil {
			existingPage, pageErr := s.repo.GetImageByPostPage(ctx, *savedPostID, pageIdx)
			if pageErr == nil && existingPage != nil {
				if params.ArchiveKey != "" && s.archiveRecorder != nil {
					if err := s.archiveRecorder.RecordArchiveEntry(ctx, params.ArchiveKey); err != nil {
						return err
					}
				}
				resultImg = existingPage
				isDuplicate = true
				return nil
			}
			if pageErr != nil && !errors.Is(pageErr, db.ErrNotFound) {
				return pageErr
			}
		}

		id, idErr := uuid.NewV7()
		if idErr != nil {
			return fmt.Errorf("generate image id: %w", idErr)
		}
		sizeBytes, commitErr := staged.staged.Commit(staged.key)
		if commitErr != nil {
			return fmt.Errorf("commit original: %w", commitErr)
		}
		committedNewBlob = true

		filename := sanitizeFilename(params.OriginalFilename, staged.ext)
		img := &db.Image{
			ID:               id,
			OriginalFilename: filename,
			StoragePath:      staged.key,
			MimeType:         staged.mimeType,
			SizeBytes:        sizeBytes,
			SHA256:           staged.sha256,
			Width:            &staged.width,
			Height:           &staged.height,
			ImportRunID:      params.ImportRunID,
			ImportSourceID:   params.ImportSourceID,
			EnableRealCls:    params.EnableRealCls,
			CreatedAt:        time.Now().UTC(),
		}
		if err := s.repo.CreateImage(ctx, img); err != nil {
			return err
		}
		if savedPostID != nil && s.postRepo != nil {
			if err := s.postRepo.LinkImagePost(ctx, &db.ImagePostLink{
				ImageID:        img.ID,
				PostID:         *savedPostID,
				PageIndex:      pageIdx,
				SourceMediaURL: params.SourceMediaURL,
			}); err != nil {
				return err
			}
		}
		if len(metaTags) > 0 && s.tagRepo != nil {
			if err := s.tagRepo.SaveSourceTags(ctx, img.ID, db.TagSourceMetadata, metaTags); err != nil {
				return err
			}
		}
		if err := s.enqueuer.EnqueueImageVariants(ctx, img.ID); err != nil {
			return err
		}
		if params.ArchiveKey != "" && s.archiveRecorder != nil {
			if err := s.archiveRecorder.RecordArchiveEntry(ctx, params.ArchiveKey); err != nil {
				return err
			}
		}
		if s.notifier != nil {
			if err := s.notifier.NotifyImageEvent(ctx, events.ImageEvent{
				Type:        events.EventImageUploaded,
				ImageID:     img.ID,
				ImportRunID: img.ImportRunID,
				Filename:    img.OriginalFilename,
				Timestamp:   img.CreatedAt,
			}); err != nil {
				return err
			}
		}
		resultImg = img
		return nil
	})
	if err != nil {
		if committedNewBlob {
			_ = s.store.Delete(staged.key)
		}
		return nil, fmt.Errorf("persist imported image metadata: %w", err)
	}
	if isDuplicate {
		out := toImage(resultImg)
		return &out, ErrDuplicateImage
	}

	out := toImage(resultImg)
	return &out, nil
}

func (s *ImageService) stageOriginal(r io.Reader) (*stagedOriginal, error) {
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
	success := false
	defer func() {
		if !success {
			staged.Discard()
		}
	}()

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
	key := originalStorageKey(sumHex, ext)
	success = true

	return &stagedOriginal{
		staged:    staged,
		key:       key,
		mimeType:  mimeType,
		sizeBytes: written,
		sha256:    sumHex,
		width:     meta.Width,
		height:    meta.Height,
		ext:       ext,
	}, nil
}

func originalStorageKey(sumHex, ext string) string {
	return path.Join("originals", sumHex[0:2], sumHex[2:4], sumHex+ext)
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

// GetArtworkDetail loads complete metadata, variants, active tags, embedding presence,
// validation info, and linked source posts for an artwork (all pages when part of a multi-image post)
// using constant-count batched DB queries.
func (s *ImageService) GetArtworkDetail(ctx context.Context, imageID uuid.UUID) (*ArtworkDetail, error) {
	rootImg, err := s.repo.GetImageByID(ctx, imageID)
	if err != nil {
		return nil, mapNotFoundDirect(err)
	}
	if rootImg.DeletedAt != nil {
		return nil, ErrNotFound
	}

	var rawPosts []db.ImagePostDetail
	if s.postRepo != nil {
		rawPosts, err = s.postRepo.ListImagePosts(ctx, imageID)
		if err != nil {
			return nil, fmt.Errorf("load image posts: %w", err)
		}
	}

	type orderedPageRef struct {
		id        uuid.UUID
		pageIndex int
	}
	primaryPages := selectPrimaryPostPages(rawPosts)
	pageRefs := make([]orderedPageRef, 0, max(1, len(primaryPages)))
	hasRootInPages := false
	for _, p := range primaryPages {
		pageRefs = append(pageRefs, orderedPageRef{id: p.ID, pageIndex: p.PageIndex})
		if p.ID == imageID {
			hasRootInPages = true
		}
	}
	if !hasRootInPages {
		pageRefs = append([]orderedPageRef{{id: imageID, pageIndex: 0}}, pageRefs...)
	}

	pageIDs := make([]uuid.UUID, 0, len(pageRefs))
	extraIDs := make([]uuid.UUID, 0, max(0, len(pageRefs)-1))
	for _, ref := range pageRefs {
		pageIDs = append(pageIDs, ref.id)
		if ref.id != imageID {
			extraIDs = append(extraIDs, ref.id)
		}
	}

	imagesByID := make(map[uuid.UUID]*db.Image, len(pageIDs))
	imagesByID[rootImg.ID] = rootImg
	if len(extraIDs) > 0 {
		loaded, err := s.repo.ListImagesByIDs(ctx, extraIDs)
		if err != nil {
			return nil, fmt.Errorf("list artwork page images: %w", err)
		}
		for id, img := range loaded {
			imagesByID[id] = img
		}
	}

	variantsByID, err := s.repo.ListImageVariantsByImageIDs(ctx, pageIDs)
	if err != nil {
		return nil, fmt.Errorf("list artwork page variants: %w", err)
	}

	tagsByID, err := s.tagRepo.ListImageTagsByImageIDs(ctx, pageIDs)
	if err != nil {
		return nil, fmt.Errorf("list artwork page tags: %w", err)
	}

	embeddingsByID, err := s.tagRepo.ListImageIDsWithEmbeddings(ctx, pageIDs)
	if err != nil {
		return nil, fmt.Errorf("check artwork page embeddings: %w", err)
	}

	var validationsByID map[uuid.UUID]*db.ImageValidation
	if s.validationRepo != nil {
		validationsByID, err = s.validationRepo.ListImageValidationsByImageIDs(ctx, pageIDs)
		if err != nil {
			return nil, fmt.Errorf("load artwork page validations: %w", err)
		}
	}

	pages := make([]ArtworkPageDetail, 0, len(pageRefs))
	for _, ref := range pageRefs {
		img, ok := imagesByID[ref.id]
		if !ok || img == nil {
			continue
		}
		rawVariants := variantsByID[ref.id]
		variants := make([]ImageVariant, 0, len(rawVariants))
		var hasThumbnail, hasPreview bool
		var thumbWidth, thumbHeight *int
		for _, v := range rawVariants {
			variants = append(variants, ImageVariant{
				ID:        v.ID,
				Kind:      v.Kind,
				MimeType:  v.MimeType,
				SizeBytes: v.SizeBytes,
				Width:     v.Width,
				Height:    v.Height,
				UpdatedAt: v.UpdatedAt,
			})
			switch v.Kind {
			case db.VariantKindThumbnail:
				hasThumbnail = true
				w, h := v.Width, v.Height
				thumbWidth, thumbHeight = &w, &h
			case db.VariantKindPreview:
				hasPreview = true
			}
		}

		tags := toImageTags(tagsByID[ref.id])
		var validation *ImageValidationSummary
		if v := validationsByID[ref.id]; v != nil {
			validation = &ImageValidationSummary{
				RealClsLabel: v.RealClsLabel,
				RealClsScore: v.RealClsScore,
				ClsLabel:     v.ClsLabel,
				ClsScore:     v.ClsScore,
				Decision:     v.Decision,
				Overridden:   img.ValidationOverride,
				EvaluatedAt:  v.EvaluatedAt,
			}
		}

		pages = append(pages, ArtworkPageDetail{
			ArtworkPageSummary: ArtworkPageSummary{
				ID:               img.ID,
				PageIndex:        ref.pageIndex,
				OriginalFilename: img.OriginalFilename,
				MimeType:         img.MimeType,
				SizeBytes:        img.SizeBytes,
				Width:            img.Width,
				Height:           img.Height,
				ThumbHash:        img.ThumbHash,
				HasThumbnail:     hasThumbnail,
				HasPreview:       hasPreview,
				ThumbnailWidth:   thumbWidth,
				ThumbnailHeight:  thumbHeight,
				TagCount:         len(tags),
				Rating:           primaryRatingFromTags(tags),
				PostedAt:         img.PostedAt,
				IsFavorite:       img.FavoritedAt != nil,
				FavoritedAt:      img.FavoritedAt,
				CreatedAt:        img.CreatedAt,
			},
			SHA256:       img.SHA256,
			HasEmbedding: embeddingsByID[ref.id],
			Variants:     variants,
			Tags:         tags,
			Validation:   validation,
		})
	}

	return &ArtworkDetail{
		ID:    rootImg.ID,
		Pages: pages,
		Posts: toArtworkPosts(rawPosts),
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
// When the image was trashed by pre-stage validation, validation_override is recorded and
// classification + tagging is enqueued so the image is never caught in a re-rejection loop.
func (s *ImageService) RestoreImage(ctx context.Context, imageID uuid.UUID) error {
	restoreFn := func(ctx context.Context) error {
		prevReason, err := s.repo.RestoreImageWithReason(ctx, imageID)
		if err != nil {
			return mapNotFoundDirect(err)
		}
		wasAutoRejected := prevReason == db.DeletedReasonValidationReal ||
			prevReason == db.DeletedReasonValidationNotPainting
		if wasAutoRejected && s.validationEnqueuer != nil {
			if err := s.validationEnqueuer.EnqueueValidateImage(ctx, imageID, true); err != nil {
				return fmt.Errorf("enqueue post-restore validation/tagging: %w", err)
			}
		}
		return nil
	}
	if s.tx != nil {
		return s.tx.RunInTx(ctx, restoreFn)
	}
	return restoreFn(ctx)
}

// PermanentlyDeleteImage atomically deletes a trashed image's DB record (plus any orphaned post),
// records its blob paths in the deleted_blobs outbox, and removes the files from disk.
func (s *ImageService) PermanentlyDeleteImage(ctx context.Context, imageID uuid.UUID) error {
	paths, err := s.repo.DeleteTrashedImage(ctx, imageID)
	if err != nil {
		return mapNotFoundDirect(err)
	}
	s.deleteAndAckBlobs(ctx, paths)
	return nil
}

// EmptyTrash permanently deletes all trashed images from the DB in bounded batches and removes
// their files from disk, also draining any previously failed blob deletions from deleted_blobs.
func (s *ImageService) EmptyTrash(ctx context.Context) (int64, error) {
	deletedCount, paths, err := s.repo.EmptyTrash(ctx)
	if err != nil {
		return 0, err
	}
	s.deleteAndAckBlobs(ctx, paths)
	s.DrainDeletedBlobs(ctx)
	return deletedCount, nil
}

// PurgeExpiredTrash permanently removes trashed images older than cutoff (optionally restricted to
// auto-rejected validation reasons), deletes their files from disk, and drains pending deleted_blobs.
func (s *ImageService) PurgeExpiredTrash(ctx context.Context, cutoff time.Time, onlyAutoRejected bool) (int64, error) {
	deletedCount, paths, err := s.repo.PurgeExpiredTrash(ctx, cutoff, onlyAutoRejected)
	if err != nil {
		return 0, err
	}
	s.deleteAndAckBlobs(ctx, paths)
	s.DrainDeletedBlobs(ctx)
	return deletedCount, nil
}

// DrainDeletedBlobs sweeps pending blob deletions recorded in deleted_blobs from prior interrupted purges.
func (s *ImageService) DrainDeletedBlobs(ctx context.Context) {
	DrainDeletedBlobs(ctx, s.repo, s.store, s.logger)
}

func (s *ImageService) deleteAndAckBlobs(ctx context.Context, paths []string) int {
	return DeleteAndAckBlobs(ctx, s.repo, s.store, paths, s.logger)
}

// DrainDeletedBlobs sweeps pending blob deletions recorded in deleted_blobs from prior interrupted purges.
func DrainDeletedBlobs(ctx context.Context, repo db.ImageRepository, store storage.Store, logger *slog.Logger) {
	const batchLimit = 500
	for {
		if ctx.Err() != nil {
			return
		}
		paths, err := repo.ListDeletedBlobs(ctx, batchLimit)
		if err != nil {
			if logger != nil {
				logger.Warn("failed to list pending deleted blobs", "error", err)
			}
			return
		}
		if len(paths) == 0 {
			return
		}
		acked := DeleteAndAckBlobs(ctx, repo, store, paths, logger)
		if acked == 0 || len(paths) < batchLimit {
			return
		}
	}
}

// DeleteAndAckBlobs removes the given blob paths from storage and acknowledges successfully removed
// entries in the deleted_blobs outbox table.
func DeleteAndAckBlobs(ctx context.Context, repo db.ImageRepository, store storage.Store, paths []string, logger *slog.Logger) int {
	if len(paths) == 0 {
		return 0
	}
	deleted := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		if err := store.Delete(p); err != nil {
			if logger != nil {
				logger.Warn("failed to delete blob file; leaving in deleted_blobs outbox", "path", p, "error", err)
			}
			continue
		}
		deleted = append(deleted, p)
	}
	if len(deleted) > 0 {
		if err := repo.AckDeletedBlobs(context.WithoutCancel(ctx), deleted); err != nil && logger != nil {
			logger.Warn("failed to acknowledge deleted blobs", "count", len(deleted), "error", err)
		}
	}
	return len(deleted)
}

// AddImageTag attaches a manual tag to an image and returns the updated active tag list.
func replaceExtension(filename, newExt string) string {
	ext := filepath.Ext(filename)
	if ext == "" {
		return filename + newExt
	}
	return strings.TrimSuffix(filename, ext) + newExt
}
