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
	ErrNotFound           = errors.New("media resource not found")
	ErrInvalidCursor      = errors.New("invalid cursor")
	ErrInvalidTag         = errors.New("invalid tag name")
	ErrInvalidCategory    = errors.New("invalid tag category")
	ErrInvalidVariant     = errors.New("invalid image variant")
	ErrInvalidSort        = errors.New("invalid sort order")
	ErrInvalidSavedSearch = errors.New("invalid saved search")
	ErrInvalidBatch       = errors.New("invalid batch operation")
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
	IsFavorite       bool
	FavoritedAt      *time.Time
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
	IsFavorite       bool
	FavoritedAt      *time.Time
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

// PostAuthor identifies a normalized external creator account linked to a post.
type PostAuthor struct {
	ID         uuid.UUID
	ExternalID string
	Name       *string
	Handle     *string
	URL        *string
	TagID      *int64
}

// ArtworkPost exposes normalized external source post metadata and author for an artwork.
type ArtworkPost struct {
	ID         uuid.UUID
	Site       string
	ExternalID string
	SourceURL  string
	Title      *string
	Caption    *string
	Author     *PostAuthor
	PostedAt   *time.Time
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

// ArtworkPageSummary represents a lightweight summary view of one page in an artwork.
type ArtworkPageSummary struct {
	ID               uuid.UUID
	PageIndex        int
	OriginalFilename string
	MimeType         string
	SizeBytes        int64
	Width            *int
	Height           *int
	ThumbHash        *string
	HasThumbnail     bool
	HasPreview       bool
	ThumbnailWidth   *int
	ThumbnailHeight  *int
	TagCount         int
	Rating           *string
	PostedAt         *time.Time
	IsFavorite       bool
	FavoritedAt      *time.Time
	CreatedAt        time.Time
}

// ArtworkPageDetail is a strict superset of ArtworkPageSummary including full metadata, variants, tags, and validation.
type ArtworkPageDetail struct {
	ArtworkPageSummary
	SHA256       string
	HasEmbedding bool
	Variants     []ImageVariant
	Tags         []ImageTag
	Validation   *ImageValidationSummary
}

// ArtworkSummary represents one artwork item in the library listing.
type ArtworkSummary struct {
	ID    uuid.UUID
	Pages []ArtworkPageSummary
	Posts []ArtworkPost
}

// ArtworkDetail bundles complete metadata for all pages and linked source posts of one artwork.
type ArtworkDetail struct {
	ID    uuid.UUID
	Pages []ArtworkPageDetail
	Posts []ArtworkPost
}

// ArtworkPage holds a page of library artworks.
type ArtworkPage struct {
	Items []ArtworkSummary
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

// SavedSearchSampleImage identifies one preview thumbnail matching a saved search.
type SavedSearchSampleImage struct {
	ID        uuid.UUID
	ThumbHash *string
	Rating    *string
}

// SavedSearch is the media-domain view of a user-defined search preset.
type SavedSearch struct {
	ID            uuid.UUID
	Name          string
	Tags          []string
	ExcludeTags   []string
	Query         string
	Tagged        string
	FavoritesOnly bool
	GroupBy       string
	Sort          string
	Position      int
	MatchCount    *int64
	SampleImages  []SavedSearchSampleImage
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// SavedSearchInput holds parameters for creating or updating a saved search.
type SavedSearchInput struct {
	Name          string
	Tags          []string
	ExcludeTags   []string
	Query         string
	Tagged        string
	FavoritesOnly bool
	GroupBy       string
	Sort          string
}

// SavedSearchListResult bundles saved searches together with the current active favorites count.
type SavedSearchListResult struct {
	Items          []SavedSearch
	FavoritesCount int64
}

// BatchAddTag describes a single tag to add across multiple images.
type BatchAddTag struct {
	Name     string
	Category string
}

// ArchiveEntry represents one verified active image prepared for streaming ZIP archive output.
type ArchiveEntry struct {
	ID               uuid.UUID
	OriginalFilename string
	StoragePath      string
	CreatedAt        time.Time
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
		PostedAt:         img.PostedAt,
		IsFavorite:       img.FavoritedAt != nil,
		FavoritedAt:      img.FavoritedAt,
		CreatedAt:        img.CreatedAt,
	}
}

func toArtworkPosts(rawPosts []db.ImagePostDetail) []ArtworkPost {
	posts := make([]ArtworkPost, 0, len(rawPosts))
	for _, rp := range rawPosts {
		var author *PostAuthor
		if rp.Post.Author != nil {
			author = &PostAuthor{
				ID:         rp.Post.Author.ID,
				ExternalID: rp.Post.Author.ExternalID,
				Name:       rp.Post.Author.Name,
				Handle:     rp.Post.Author.Handle,
				URL:        rp.Post.Author.URL,
				TagID:      rp.Post.Author.TagID,
			}
		}
		posts = append(posts, ArtworkPost{
			ID:         rp.Post.ID,
			Site:       rp.Post.Site,
			ExternalID: rp.Post.ExternalID,
			SourceURL:  rp.Post.SourceURL,
			Title:      rp.Post.Title,
			Caption:    rp.Post.Caption,
			Author:     author,
			PostedAt:   rp.Post.PostedAt,
		})
	}
	return posts
}

func selectPrimaryPostPages(rawPosts []db.ImagePostDetail) []db.PostPageSummary {
	for _, rp := range rawPosts {
		if len(rp.Pages) > 1 {
			return rp.Pages
		}
	}
	if len(rawPosts) > 0 && len(rawPosts[0].Pages) > 0 {
		return rawPosts[0].Pages
	}
	return nil
}

func primaryRatingFromTags(tags []ImageTag) *string {
	var best *ImageTag
	for i := range tags {
		tg := &tags[i]
		if tg.Category != db.TagCategoryRating {
			continue
		}
		if best == nil {
			best = tg
			continue
		}
		tgManual := tg.Source == db.TagSourceManualAdded
		bestManual := best.Source == db.TagSourceManualAdded
		if tgManual != bestManual {
			if tgManual {
				best = tg
			}
			continue
		}
		tgConf := float32(-1)
		if tg.Confidence != nil {
			tgConf = *tg.Confidence
		}
		bestConf := float32(-1)
		if best.Confidence != nil {
			bestConf = *best.Confidence
		}
		if tgConf != bestConf {
			if tgConf > bestConf {
				best = tg
			}
			continue
		}
		if tg.Name < best.Name {
			best = tg
		}
	}
	if best == nil {
		return nil
	}
	name := best.Name
	return &name
}

func toArtworkPageSummaryFromLibraryItem(item db.LibraryImageItem, pageIndex int) ArtworkPageSummary {
	return ArtworkPageSummary{
		ID:               item.ID,
		PageIndex:        pageIndex,
		OriginalFilename: item.OriginalFilename,
		MimeType:         item.MimeType,
		SizeBytes:        item.SizeBytes,
		Width:            item.Width,
		Height:           item.Height,
		ThumbHash:        item.ThumbHash,
		HasThumbnail:     item.HasThumbnail,
		HasPreview:       item.HasPreview,
		ThumbnailWidth:   item.ThumbnailWidth,
		ThumbnailHeight:  item.ThumbnailHeight,
		TagCount:         item.TagCount,
		Rating:           item.Rating,
		PostedAt:         item.PostedAt,
		IsFavorite:       item.FavoritedAt != nil,
		FavoritedAt:      item.FavoritedAt,
		CreatedAt:        item.CreatedAt,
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
		IsFavorite:       item.FavoritedAt != nil,
		FavoritedAt:      item.FavoritedAt,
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
