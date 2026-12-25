package media

import (
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/yasamari/tan/backend/internal/db"
)

const VariantOriginal = "original"

var (
	ErrNotFound        = errors.New("media resource not found")
	ErrInvalidCursor   = errors.New("invalid cursor")
	ErrInvalidTag      = errors.New("invalid tag name")
	ErrInvalidCategory = errors.New("invalid tag category")
	ErrInvalidVariant  = errors.New("invalid image variant")
)

// Image is the media-domain view of an uploaded original image.
type Image struct {
	ID               uuid.UUID
	OriginalFilename string
	StoragePath      string
	MimeType         string
	SizeBytes        int64
	SHA256           string
	Width            *int
	Height           *int
	ThumbHash        *string
	PostedAt         *time.Time
	CreatedAt        time.Time
}

// ImageVariant is the media-domain view of a generated derivative variant.
type ImageVariant struct {
	ID        uuid.UUID
	Kind      string
	MimeType  string
	SizeBytes int64
	Width     int
	Height    int
	UpdatedAt time.Time
}

// ImageTag is the media-domain view of an active tag attached to an image.
type ImageTag struct {
	TagID        int64
	Name         string
	Category     string
	Source       string
	Confidence   *float32
	Translations map[string]string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ImageSummary is a lightweight media-domain view for library and similarity grids.
type ImageSummary struct {
	ID               uuid.UUID
	OriginalFilename string
	MimeType         string
	SizeBytes        int64
	Width            *int
	Height           *int
	ThumbHash        *string
	PostedAt         *time.Time
	CreatedAt        time.Time
	HasThumbnail     bool
	HasPreview       bool
	ThumbnailWidth   *int
	ThumbnailHeight  *int
	TagCount         int
	Rating           *string
	PostID           *uuid.UUID
	PostSite         *string
	PageIndex        *int
	PostImageCount   int
}

// PostPage identifies a sibling page within the same external source post.
type PostPage struct {
	ID        uuid.UUID
	PageIndex int
	ThumbHash *string
	Width     *int
	Height    *int
	Rating    *string
}

// PostAuthor identifies a normalized external creator account linked to a post.
type PostAuthor struct {
	ID         uuid.UUID
	ExternalID string
	Name       *string
	Handle     *string
	URL        *string
	TagID      *int64
}

// ImagePost bundles source post metadata, normalized author, and sibling pages for an imported artwork.
type ImagePost struct {
	ID             uuid.UUID
	Site           string
	ExternalID     string
	SourceURL      string
	SourceMediaURL *string
	Title          *string
	Caption        *string
	Author         *PostAuthor
	PostedAt       *time.Time
	PageIndex      int
	Pages          []PostPage
}

// ImageValidationSummary exposes pre-stage validation/classification results on artwork detail.
type ImageValidationSummary struct {
	RealClsLabel *string
	RealClsScore *float32
	ClsLabel     *string
	ClsScore     *float32
	Decision     string
	Overridden   bool
	EvaluatedAt  time.Time
}

// ImageDetail bundles complete metadata, variants, active tags, linked source posts, and validation info for one artwork.
type ImageDetail struct {
	Image        Image
	Variants     []ImageVariant
	Tags         []ImageTag
	HasEmbedding bool
	Posts        []ImagePost
	Validation   *ImageValidationSummary
}

// LibraryPage holds a page of library images.
type LibraryPage struct {
	Items []ImageSummary
}

// TrashedImage pairs a library image summary with its deletion timestamp and reason.
type TrashedImage struct {
	ImageSummary
	DeletedAt     time.Time
	DeletedReason *string
}

// TrashPage holds a page of trashed images and the total trashed count.
type TrashPage struct {
	Items      []TrashedImage
	TotalCount int64
}

// SimilarImage pairs a library image summary with its cosine similarity score.
type SimilarImage struct {
	ImageSummary
	Similarity float64
}

// SimilarImagesResult holds similar images and whether the source image has an embedding.
type SimilarImagesResult struct {
	Items        []SimilarImage
	HasEmbedding bool
}

// Tag is the media-domain view of a canonical tag.
type Tag struct {
	ID        int64
	Name      string
	Category  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TagSampleImage identifies a sample image for a tag along with its optional ThumbHash placeholder.
type TagSampleImage struct {
	ID        uuid.UUID
	ThumbHash *string
}

// TagWithStats summarizes a tag together with active image count and optional sample images.
type TagWithStats struct {
	ID             int64
	Name           string
	Category       string
	ImageCount     int64
	Translations   map[string]string
	SampleImageIDs []uuid.UUID
	SampleImages   []TagSampleImage
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// TagListFilter specifies filtering, sorting, and pagination options for listing tags.
type TagListFilter struct {
	Query          string
	Names          []string
	Category       string
	Sort           string
	OnlyUsed       bool
	IncludeSamples bool
	SafeMode       bool
	Limit          int
	Offset         int
}

// TagListResult holds paginated tag results and per-category counts for the current base filter.
type TagListResult struct {
	Items          []TagWithStats
	TotalCount     int64
	CategoryCounts map[string]int64
	HasMore        bool
}

// OpenedImageFile holds a seekable reader and HTTP metadata for serving an original or derived image.
type OpenedImageFile struct {
	Reader     io.ReadSeekCloser
	MimeType   string
	Filename   string
	ETag       string
	ModTime    time.Time
	IsFallback bool
	IsOriginal bool
}

func toImage(img *db.Image) Image {
	if img == nil {
		return Image{}
	}
	return Image{
		ID:               img.ID,
		OriginalFilename: img.OriginalFilename,
		StoragePath:      img.StoragePath,
		MimeType:         img.MimeType,
		SizeBytes:        img.SizeBytes,
		SHA256:           img.SHA256,
		Width:            img.Width,
		Height:           img.Height,
		ThumbHash:        img.ThumbHash,
		CreatedAt:        img.CreatedAt,
	}
}

func toImageSummary(item db.LibraryImageItem) ImageSummary {
	postCount := item.PostImageCount
	if postCount <= 0 {
		postCount = 1
	}
	return ImageSummary{
		ID:               item.ID,
		OriginalFilename: item.OriginalFilename,
		MimeType:         item.MimeType,
		SizeBytes:        item.SizeBytes,
		Width:            item.Width,
		Height:           item.Height,
		ThumbHash:        item.ThumbHash,
		PostedAt:         item.PostedAt,
		CreatedAt:        item.CreatedAt,
		HasThumbnail:     item.HasThumbnail,
		HasPreview:       item.HasPreview,
		ThumbnailWidth:   item.ThumbnailWidth,
		ThumbnailHeight:  item.ThumbnailHeight,
		TagCount:         item.TagCount,
		Rating:           item.Rating,
		PostID:           item.PostID,
		PostSite:         item.PostSite,
		PageIndex:        item.PageIndex,
		PostImageCount:   postCount,
	}
}

func toImageTags(tags []db.ImageTagWithDetails) []ImageTag {
	out := make([]ImageTag, 0, len(tags))
	for _, t := range tags {
		out = append(out, ImageTag{
			TagID:        t.TagID,
			Name:         t.Name,
			Category:     t.Category,
			Source:       t.Source,
			Confidence:   t.Confidence,
			Translations: t.Translations,
			CreatedAt:    t.CreatedAt,
			UpdatedAt:    t.UpdatedAt,
		})
	}
	return out
}

func mapNotFound[T any](v T, err error) (T, error) {
	var zero T
	if errors.Is(err, db.ErrNotFound) {
		return zero, ErrNotFound
	}
	return zero, err
}

func mapNotFoundDirect(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return ErrNotFound
	}
	return err
}
