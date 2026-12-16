package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

const VariantOriginal = "original"

var (
	ErrNotFound        = db.ErrNotFound
	ErrForbidden       = errors.New("forbidden")
	ErrInvalidCursor   = errors.New("invalid cursor")
	ErrInvalidTag      = errors.New("invalid tag name")
	ErrInvalidCategory = errors.New("invalid tag category")
	ErrInvalidVariant  = errors.New("invalid image variant")
)

// ListImagesParams defines filters and keyset cursor pagination for library queries.
type ListImagesParams struct {
	Tags        []string
	ExcludeTags []string
	Query       string
	Tagged      string
	Sort        string
	Cursor      string
	Limit       int
}

// ImageDetail bundles complete metadata, variants, active tags, and viewer permissions for one artwork.
type ImageDetail struct {
	Image            db.Image
	UploaderUsername *string
	Variants         []db.ImageVariant
	Tags             []db.ImageTagWithDetails
	HasEmbedding     bool
	CanDelete        bool
}

// OpenedImageFile holds an open file handle and HTTP metadata for serving an original or derived image.
type OpenedImageFile struct {
	File       *os.File
	MimeType   string
	Filename   string
	ETag       string
	ModTime    time.Time
	IsFallback bool
	IsOriginal bool
}

// ListImages returns a paginated page of library images plus an opaque next cursor.
func (s *Service) ListImages(ctx context.Context, params ListImagesParams) (*db.LibraryPage, string, error) {
	cursor, err := db.DecodeLibraryCursor(params.Cursor)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidCursor, err)
	}

	page, err := s.repo.ListLibraryImages(ctx, db.LibraryFilter{
		Tags:        normalizeDistinctTags(params.Tags),
		ExcludeTags: normalizeDistinctTags(params.ExcludeTags),
		Query:       strings.TrimSpace(params.Query),
		Tagged:      params.Tagged,
		Sort:        params.Sort,
		Cursor:      cursor,
		Limit:       params.Limit,
	})
	if err != nil {
		return nil, "", err
	}

	nextCursor, err := db.EncodeLibraryCursor(page.NextCursor)
	if err != nil {
		return nil, "", err
	}
	return page, nextCursor, nil
}

// GetImageDetail loads complete artwork metadata, variants, tags, and delete permission for viewerID.
func (s *Service) GetImageDetail(ctx context.Context, imageID, viewerID uuid.UUID, viewerRole string) (*ImageDetail, error) {
	rec, err := s.repo.GetImageDetail(ctx, imageID)
	if err != nil {
		return nil, err
	}

	var (
		tags         []db.ImageTagWithDetails
		hasEmbedding bool
	)
	if s.tagRepo != nil {
		tags, err = s.tagRepo.ListImageTags(ctx, imageID)
		if err != nil {
			return nil, fmt.Errorf("list image tags: %w", err)
		}
		hasEmbedding, err = s.tagRepo.HasImageEmbedding(ctx, imageID)
		if err != nil {
			return nil, fmt.Errorf("check image embedding: %w", err)
		}
	}
	if tags == nil {
		tags = []db.ImageTagWithDetails{}
	}

	return &ImageDetail{
		Image:            rec.Image,
		UploaderUsername: rec.UploaderUsername,
		Variants:         rec.Variants,
		Tags:             tags,
		HasEmbedding:     hasEmbedding,
		CanDelete:        viewerRole == db.RoleAdmin || rec.Image.UserID == viewerID,
	}, nil
}

// OpenImageFile opens the requested variant (thumbnail, preview, or original), falling back to the
// original image if a requested derivative has not been generated yet.
func (s *Service) OpenImageFile(ctx context.Context, imageID uuid.UUID, variantKind string) (*OpenedImageFile, error) {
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
		return nil, err
	}

	isFallback := false
	if variantKind != VariantOriginal {
		variant, err := s.repo.GetImageVariant(ctx, imageID, variantKind)
		if err == nil {
			absPath, resolveErr := s.store.ResolvePath(variant.StoragePath)
			if resolveErr == nil {
				f, openErr := os.Open(absPath)
				if openErr == nil {
					info, statErr := f.Stat()
					if statErr == nil && !info.IsDir() {
						modTime := variant.UpdatedAt.UTC()
						if modTime.IsZero() {
							modTime = info.ModTime().UTC()
						}
						return &OpenedImageFile{
							File:     f,
							MimeType: variant.MimeType,
							Filename: replaceExtension(img.OriginalFilename, ".webp"),
							ETag:     fmt.Sprintf(`"%s-%s-%d"`, img.SHA256, variantKind, modTime.UnixNano()),
							ModTime:  modTime,
						}, nil
					}
					_ = f.Close()
				}
			}
		} else if !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
		isFallback = true
	}

	absPath, err := s.store.ResolvePath(img.StoragePath)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("open image file: %w", err)
	}
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		_ = f.Close()
		if err != nil {
			return nil, fmt.Errorf("stat image file: %w", err)
		}
		return nil, ErrNotFound
	}

	modTime := img.CreatedAt.UTC()
	if modTime.IsZero() {
		modTime = info.ModTime().UTC()
	}
	etag := fmt.Sprintf(`"%s-original"`, img.SHA256)
	if isFallback {
		etag = fmt.Sprintf(`"%s-fallback-%s"`, img.SHA256, variantKind)
	}

	return &OpenedImageFile{
		File:       f,
		MimeType:   img.MimeType,
		Filename:   img.OriginalFilename,
		ETag:       etag,
		ModTime:    modTime,
		IsFallback: isFallback,
		IsOriginal: variantKind == VariantOriginal,
	}, nil
}

// DeleteImage enforces ownership/admin permissions, deletes DB records, and best-effort deletes files on disk.
func (s *Service) DeleteImage(ctx context.Context, imageID, actorID uuid.UUID, actorRole string) error {
	img, err := s.repo.GetImageByID(ctx, imageID)
	if err != nil {
		return err
	}
	if actorRole != db.RoleAdmin && img.UserID != actorID {
		return ErrForbidden
	}

	variants, err := s.repo.ListImageVariants(ctx, imageID)
	if err != nil {
		return fmt.Errorf("list variants before delete: %w", err)
	}

	if err := s.repo.DeleteImage(ctx, imageID); err != nil {
		return err
	}

	_ = s.store.Delete(img.StoragePath)
	for _, v := range variants {
		_ = s.store.Delete(v.StoragePath)
	}
	return nil
}

// ListSimilarImages returns visually similar images for imageID.
func (s *Service) ListSimilarImages(ctx context.Context, imageID uuid.UUID, limit int) ([]db.SimilarImageItem, bool, error) {
	return s.repo.ListSimilarImages(ctx, imageID, limit)
}

// AddImageTag attaches a manual tag to an image and returns the updated active tag list.
func (s *Service) AddImageTag(ctx context.Context, imageID uuid.UUID, name, category string) ([]db.ImageTagWithDetails, error) {
	if s.tagRepo == nil {
		return nil, errors.New("tag repository is unavailable")
	}
	norm := db.NormalizeTagName(name)
	if norm == "" {
		return nil, ErrInvalidTag
	}
	if category != "" && !db.IsValidTagCategory(category) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidCategory, category)
	}

	if err := s.tagRepo.AddManualImageTag(ctx, imageID, norm, category); err != nil {
		return nil, err
	}
	return s.tagRepo.ListImageTags(ctx, imageID)
}

// RemoveImageTag suppresses a tag on an image by tag ID and returns the updated active tag list.
func (s *Service) RemoveImageTag(ctx context.Context, imageID uuid.UUID, tagID int64) ([]db.ImageTagWithDetails, error) {
	if s.tagRepo == nil {
		return nil, errors.New("tag repository is unavailable")
	}
	if err := s.tagRepo.RemoveManualImageTagByID(ctx, imageID, tagID); err != nil {
		return nil, err
	}
	return s.tagRepo.ListImageTags(ctx, imageID)
}

// ListTags returns paginated tags and per-category counts.
func (s *Service) ListTags(ctx context.Context, filter db.TagListFilter) (*db.TagListResult, error) {
	if s.tagRepo == nil {
		return nil, errors.New("tag repository is unavailable")
	}
	if filter.Category != "" && !db.IsValidTagCategory(filter.Category) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidCategory, filter.Category)
	}
	return s.tagRepo.ListTags(ctx, filter)
}

// UpdateTagCategory updates the category of an existing tag.
func (s *Service) UpdateTagCategory(ctx context.Context, tagID int64, category string) (*db.Tag, error) {
	if s.tagRepo == nil {
		return nil, errors.New("tag repository is unavailable")
	}
	if !db.IsValidTagCategory(category) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidCategory, category)
	}
	return s.tagRepo.UpdateTagCategory(ctx, tagID, category)
}

func normalizeDistinctTags(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		norm := db.NormalizeTagName(entry)
		if norm == "" {
			continue
		}
		if _, exists := seen[norm]; exists {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

func replaceExtension(filename, newExt string) string {
	ext := filepath.Ext(filename)
	if ext == "" {
		return filename + newExt
	}
	return strings.TrimSuffix(filename, ext) + newExt
}
