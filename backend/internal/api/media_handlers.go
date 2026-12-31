package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/media"
)

// ImageResponse represents metadata for an uploaded original image.
type ImageResponse struct {
	ID               string    `json:"id" format:"uuid" doc:"Image ID"`
	OriginalFilename string    `json:"original_filename" doc:"Sanitized original filename"`
	MimeType         string    `json:"mime_type" doc:"Detected MIME type"`
	SizeBytes        int64     `json:"size_bytes" doc:"File size in bytes"`
	SHA256           string    `json:"sha256" doc:"Hex-encoded SHA-256 digest of the original file"`
	Width            *int      `json:"width,omitempty" doc:"Image width in pixels if known"`
	Height           *int      `json:"height,omitempty" doc:"Image height in pixels if known"`
	CreatedAt        time.Time `json:"created_at" doc:"Upload timestamp"`
}

// ImageSummaryResponse represents a lightweight image item for library and similarity grids.
type ImageSummaryResponse struct {
	ID               string    `json:"id" format:"uuid" doc:"Image ID"`
	OriginalFilename string    `json:"original_filename" doc:"Sanitized original filename"`
	MimeType         string    `json:"mime_type" doc:"Detected MIME type"`
	SizeBytes        int64     `json:"size_bytes" doc:"File size in bytes"`
	Width            *int      `json:"width,omitempty" doc:"Image width in pixels if known"`
	Height           *int      `json:"height,omitempty" doc:"Image height in pixels if known"`
	ThumbHash        *string    `json:"thumbhash,omitempty" doc:"Base64-encoded ThumbHash placeholder if generated"`
	PostedAt         *time.Time `json:"posted_at,omitempty" doc:"Original publication timestamp from source post if available"`
	IsFavorite       bool       `json:"is_favorite" doc:"Whether this image is marked as favorite"`
	FavoritedAt      *time.Time `json:"favorited_at,omitempty" doc:"Timestamp when the image was marked as favorite"`
	CreatedAt        time.Time  `json:"created_at" doc:"Upload timestamp"`
	HasThumbnail     bool      `json:"has_thumbnail" doc:"Whether a WebP thumbnail variant is available"`
	HasPreview       bool      `json:"has_preview" doc:"Whether a WebP preview variant is available"`
	ThumbnailWidth   *int      `json:"thumbnail_width,omitempty" doc:"Thumbnail width in pixels if generated"`
	ThumbnailHeight  *int      `json:"thumbnail_height,omitempty" doc:"Thumbnail height in pixels if generated"`
	TagCount         int       `json:"tag_count" doc:"Count of active tags attached to this image"`
	Rating           *string   `json:"rating,omitempty" doc:"Primary rating tag if assigned"`
	PostID           *string   `json:"post_id,omitempty" format:"uuid" doc:"Source post ID if imported from an external site"`
	PostSite         *string   `json:"post_site,omitempty" doc:"Normalized source site key"`
	PageIndex        *int      `json:"page_index,omitempty" doc:"0-based page index within the post"`
	PostImageCount   int       `json:"post_image_count" doc:"Total active images belonging to the same source post (1 when standalone)"`
}

// PostAuthorResponse exposes normalized external creator information linked to a post.
type PostAuthorResponse struct {
	ID         string  `json:"id" format:"uuid"`
	ExternalID string  `json:"external_id"`
	Name       *string `json:"name,omitempty"`
	Handle     *string `json:"handle,omitempty"`
	URL        *string `json:"url,omitempty"`
	TagID      *int64  `json:"tag_id,omitempty"`
}

// ArtworkPostResponse exposes normalized external source post metadata and nested author for an artwork.
type ArtworkPostResponse struct {
	ID         string              `json:"id" format:"uuid"`
	Site       string              `json:"site"`
	ExternalID string              `json:"external_id"`
	SourceURL  string              `json:"source_url"`
	Title      *string             `json:"title,omitempty"`
	Caption    *string             `json:"caption,omitempty"`
	Author     *PostAuthorResponse `json:"author,omitempty"`
	PostedAt   *time.Time          `json:"posted_at,omitempty"`
}

// ImageValidationResponse exposes pre-stage validation/classification scores on artwork detail.
type ImageValidationResponse struct {
	RealClsLabel *string   `json:"real_cls_label,omitempty"`
	RealClsScore *float32  `json:"real_cls_score,omitempty"`
	ClsLabel     *string   `json:"cls_label,omitempty"`
	ClsScore     *float32  `json:"cls_score,omitempty"`
	Decision     string    `json:"decision"`
	Overridden   bool      `json:"overridden"`
	EvaluatedAt  time.Time `json:"evaluated_at"`
}

// ImageVariantResponse represents a generated derivative variant on disk.
type ImageVariantResponse struct {
	ID        string    `json:"id" format:"uuid" doc:"Variant ID"`
	Kind      string    `json:"kind" doc:"Variant kind (thumbnail or preview)"`
	MimeType  string    `json:"mime_type" doc:"Variant MIME type"`
	SizeBytes int64     `json:"size_bytes" doc:"Variant file size in bytes"`
	Width     int       `json:"width" doc:"Variant width in pixels"`
	Height    int       `json:"height" doc:"Variant height in pixels"`
	UpdatedAt time.Time `json:"updated_at" doc:"Variant last updated timestamp"`
}

// ImageTagResponse represents an active tag attached to an image.
type ImageTagResponse struct {
	TagID        int64             `json:"tag_id" doc:"Canonical tag ID"`
	Name         string            `json:"name" doc:"Canonical tag name"`
	Category     string            `json:"category" doc:"Tag category"`
	Source       string            `json:"source" doc:"Assignment source (auto or manual_added)"`
	Confidence   *float32          `json:"confidence,omitempty" doc:"Model confidence score when auto-tagged"`
	Translations map[string]string `json:"translations,omitempty" doc:"Display translations keyed by language code"`
	CreatedAt    time.Time         `json:"created_at" doc:"Tag assignment creation timestamp"`
	UpdatedAt    time.Time         `json:"updated_at" doc:"Tag assignment update timestamp"`
}

// ArtworkPageSummaryResponse represents one page inside an artwork summary listing.
type ArtworkPageSummaryResponse struct {
	ID               string     `json:"id" format:"uuid" doc:"Image ID"`
	PageIndex        int        `json:"page_index" doc:"0-based page index within the artwork"`
	OriginalFilename string     `json:"original_filename" doc:"Sanitized original filename"`
	MimeType         string     `json:"mime_type" doc:"Detected MIME type"`
	SizeBytes        int64      `json:"size_bytes" doc:"Original file size in bytes"`
	Width            *int       `json:"width,omitempty" doc:"Image width in pixels if known"`
	Height           *int       `json:"height,omitempty" doc:"Image height in pixels if known"`
	ThumbHash        *string    `json:"thumbhash,omitempty" doc:"Base64-encoded ThumbHash placeholder if generated"`
	HasThumbnail     bool       `json:"has_thumbnail" doc:"Whether a WebP thumbnail variant is available"`
	HasPreview       bool       `json:"has_preview" doc:"Whether a WebP preview variant is available"`
	ThumbnailWidth   *int       `json:"thumbnail_width,omitempty" doc:"Thumbnail width in pixels if generated"`
	ThumbnailHeight  *int       `json:"thumbnail_height,omitempty" doc:"Thumbnail height in pixels if generated"`
	TagCount         int        `json:"tag_count" doc:"Count of active tags attached to this page"`
	Rating           *string    `json:"rating,omitempty" doc:"Primary rating tag if assigned"`
	PostedAt         *time.Time `json:"posted_at,omitempty" doc:"Original publication timestamp from source post if available"`
	IsFavorite       bool       `json:"is_favorite" doc:"Whether this page is marked as favorite"`
	FavoritedAt      *time.Time `json:"favorited_at,omitempty" doc:"Timestamp when this page was marked as favorite"`
	CreatedAt        time.Time  `json:"created_at" doc:"Upload timestamp"`
}

// ArtworkPageDetailResponse is a strict superset of ArtworkPageSummaryResponse including full metadata, variants, tags, and validation.
type ArtworkPageDetailResponse struct {
	ArtworkPageSummaryResponse
	SHA256       string                   `json:"sha256" doc:"Hex-encoded SHA-256 digest of the original file"`
	HasEmbedding bool                     `json:"has_embedding" doc:"Whether a visual similarity embedding is stored"`
	Variants     []ImageVariantResponse   `json:"variants" nullable:"false" doc:"Available generated image variants"`
	Tags         []ImageTagResponse       `json:"tags" nullable:"false" doc:"Active tags attached to this page"`
	Validation   *ImageValidationResponse `json:"validation,omitempty" doc:"Pre-stage validation and classification summary"`
}

// ArtworkSummaryResponse represents one artwork item (1 or more ordered pages plus source posts) in the artworks listing.
type ArtworkSummaryResponse struct {
	ID    string                       `json:"id" format:"uuid" doc:"Representative image ID of the artwork"`
	Pages []ArtworkPageSummaryResponse `json:"pages" nullable:"false" doc:"Ordered pages belonging to this artwork"`
	Posts []ArtworkPostResponse        `json:"posts" nullable:"false" doc:"Linked external source posts"`
}

// ArtworkDetailResponse represents full detail for an artwork (all pages and linked source posts).
type ArtworkDetailResponse struct {
	ID    string                      `json:"id" format:"uuid" doc:"Requested image ID within the artwork"`
	Pages []ArtworkPageDetailResponse `json:"pages" nullable:"false" doc:"Ordered pages with complete metadata, variants, tags, and validation"`
	Posts []ArtworkPostResponse       `json:"posts" nullable:"false" doc:"Linked external source posts"`
}

type UploadImageInput struct {
	RawBody huma.MultipartFormFiles[struct {
		File huma.FormFile `form:"file" required:"true" doc:"Image file to upload (PNG, JPEG, WebP, GIF, AVIF, BMP)"`
	}]
}

type UploadImageOutput struct {
	Body ImageResponse
}

func registerMediaRoutes(group *huma.Group, imageSvc ImageService, logger *slog.Logger) {
	huma.Register(group, huma.Operation{
		OperationID:     "uploadImage",
		Method:          http.MethodPost,
		Path:            "/images",
		Summary:         "Upload image",
		Description:     "Uploads an original image file, stores it on local disk, and records its metadata.",
		Tags:            []string{"Images"},
		DefaultStatus:   http.StatusCreated,
		MaxBodyBytes:    -1,
		BodyReadTimeout: 60 * time.Second,
	}, func(ctx context.Context, input *UploadImageInput) (*UploadImageOutput, error) {
		data := input.RawBody.Data()
		if !data.File.IsSet || data.File.File == nil {
			return nil, huma.Error422UnprocessableEntity(
				"Image file is required",
				&huma.ErrorDetail{Location: "body.file", Message: "Please select an image file"},
			)
		}
		defer func() { _ = data.File.Close() }()

		img, err := imageSvc.Upload(ctx, media.UploadParams{
			OriginalFilename: data.File.Filename,
			Reader:           data.File,
		})
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		return &UploadImageOutput{
			Body: ImageResponse{
				ID:               img.ID.String(),
				OriginalFilename: img.OriginalFilename,
				MimeType:         img.MimeType,
				SizeBytes:        img.SizeBytes,
				SHA256:           img.SHA256,
				Width:            img.Width,
				Height:           img.Height,
				CreatedAt:        img.CreatedAt,
			},
		}, nil
	})
}

func parseUUIDPathParam(raw, location string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, huma.Error422UnprocessableEntity(
			"Invalid identifier",
			&huma.ErrorDetail{Location: location, Message: "Must be a valid UUID"},
		)
	}
	return id, nil
}

func toImageSummaryResponse(item media.ImageSummary) ImageSummaryResponse {
	var postID *string
	if item.PostID != nil {
		s := item.PostID.String()
		postID = &s
	}
	postCount := item.PostImageCount
	if postCount <= 0 {
		postCount = 1
	}
	return ImageSummaryResponse{
		ID:               item.ID.String(),
		OriginalFilename: item.OriginalFilename,
		MimeType:         item.MimeType,
		SizeBytes:        item.SizeBytes,
		Width:            item.Width,
		Height:           item.Height,
		ThumbHash:        item.ThumbHash,
		PostedAt:         item.PostedAt,
		IsFavorite:       item.IsFavorite,
		FavoritedAt:      item.FavoritedAt,
		CreatedAt:        item.CreatedAt,
		HasThumbnail:     item.HasThumbnail,
		HasPreview:       item.HasPreview,
		ThumbnailWidth:   item.ThumbnailWidth,
		ThumbnailHeight:  item.ThumbnailHeight,
		TagCount:         item.TagCount,
		Rating:           item.Rating,
		PostID:           postID,
		PostSite:         item.PostSite,
		PageIndex:        item.PageIndex,
		PostImageCount:   postCount,
	}
}

func toImageTagResponses(tags []media.ImageTag) []ImageTagResponse {
	out := make([]ImageTagResponse, 0, len(tags))
	for _, t := range tags {
		out = append(out, ImageTagResponse{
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

func toArtworkPostResponses(posts []media.ArtworkPost) []ArtworkPostResponse {
	out := make([]ArtworkPostResponse, 0, len(posts))
	for _, dp := range posts {
		var authorResp *PostAuthorResponse
		if dp.Author != nil {
			authorResp = &PostAuthorResponse{
				ID:         dp.Author.ID.String(),
				ExternalID: dp.Author.ExternalID,
				Name:       dp.Author.Name,
				Handle:     dp.Author.Handle,
				URL:        dp.Author.URL,
				TagID:      dp.Author.TagID,
			}
		}
		out = append(out, ArtworkPostResponse{
			ID:         dp.ID.String(),
			Site:       dp.Site,
			ExternalID: dp.ExternalID,
			SourceURL:  dp.SourceURL,
			Title:      dp.Title,
			Caption:    dp.Caption,
			Author:     authorResp,
			PostedAt:   dp.PostedAt,
		})
	}
	return out
}

func toArtworkPageSummaryResponse(p media.ArtworkPageSummary) ArtworkPageSummaryResponse {
	return ArtworkPageSummaryResponse{
		ID:               p.ID.String(),
		PageIndex:        p.PageIndex,
		OriginalFilename: p.OriginalFilename,
		MimeType:         p.MimeType,
		SizeBytes:        p.SizeBytes,
		Width:            p.Width,
		Height:           p.Height,
		ThumbHash:        p.ThumbHash,
		HasThumbnail:     p.HasThumbnail,
		HasPreview:       p.HasPreview,
		ThumbnailWidth:   p.ThumbnailWidth,
		ThumbnailHeight:  p.ThumbnailHeight,
		TagCount:         p.TagCount,
		Rating:           p.Rating,
		PostedAt:         p.PostedAt,
		IsFavorite:       p.IsFavorite,
		FavoritedAt:      p.FavoritedAt,
		CreatedAt:        p.CreatedAt,
	}
}

func toArtworkPageDetailResponse(p media.ArtworkPageDetail) ArtworkPageDetailResponse {
	variants := make([]ImageVariantResponse, 0, len(p.Variants))
	for _, v := range p.Variants {
		variants = append(variants, ImageVariantResponse{
			ID:        v.ID.String(),
			Kind:      v.Kind,
			MimeType:  v.MimeType,
			SizeBytes: v.SizeBytes,
			Width:     v.Width,
			Height:    v.Height,
			UpdatedAt: v.UpdatedAt,
		})
	}
	var valResp *ImageValidationResponse
	if p.Validation != nil {
		valResp = &ImageValidationResponse{
			RealClsLabel: p.Validation.RealClsLabel,
			RealClsScore: p.Validation.RealClsScore,
			ClsLabel:     p.Validation.ClsLabel,
			ClsScore:     p.Validation.ClsScore,
			Decision:     p.Validation.Decision,
			Overridden:   p.Validation.Overridden,
			EvaluatedAt:  p.Validation.EvaluatedAt,
		}
	}
	return ArtworkPageDetailResponse{
		ArtworkPageSummaryResponse: toArtworkPageSummaryResponse(p.ArtworkPageSummary),
		SHA256:                     p.SHA256,
		HasEmbedding:               p.HasEmbedding,
		Variants:                   variants,
		Tags:                       toImageTagResponses(p.Tags),
		Validation:                 valResp,
	}
}

func mapMediaError(logger *slog.Logger, err error) error {
	switch {
	case errors.Is(err, media.ErrEmptyFile):
		return huma.Error422UnprocessableEntity(
			"Uploaded file is empty",
			&huma.ErrorDetail{Location: "body.file", Message: "Uploaded file is empty"},
		)
	case errors.Is(err, media.ErrUnsupportedMediaType):
		return huma.NewError(
			http.StatusUnsupportedMediaType,
			"Unsupported image format (supported: PNG, JPEG, WebP, GIF, AVIF, BMP)",
		)
	case errors.Is(err, media.ErrInvalidImage):
		return huma.Error422UnprocessableEntity(
			"Invalid or corrupted image file",
			&huma.ErrorDetail{Location: "body.file", Message: "Uploaded file could not be decoded as a valid image"},
		)
	case errors.Is(err, media.ErrFileTooLarge):
		return huma.NewError(
			http.StatusRequestEntityTooLarge,
			"Uploaded file exceeds maximum allowed size",
		)
	case errors.Is(err, media.ErrNotFound):
		return huma.Error404NotFound("Resource not found")
	case errors.Is(err, media.ErrInvalidCursor):
		return huma.Error422UnprocessableEntity(
			"Invalid pagination cursor",
			&huma.ErrorDetail{Location: "query.cursor", Message: "Cursor is malformed"},
		)
	case errors.Is(err, media.ErrInvalidTag):
		return huma.Error422UnprocessableEntity(
			"Invalid tag name",
			&huma.ErrorDetail{Location: "body.name", Message: "Tag name must not be empty"},
		)
	case errors.Is(err, media.ErrInvalidCategory):
		return huma.Error422UnprocessableEntity(
			"Invalid tag category",
			&huma.ErrorDetail{Location: "category", Message: "Unsupported tag category"},
		)
	case errors.Is(err, media.ErrInvalidVariant):
		return huma.Error422UnprocessableEntity(
			"Invalid image variant",
			&huma.ErrorDetail{Location: "query.variant", Message: "Variant must be thumbnail, preview, or original"},
		)
	case errors.Is(err, media.ErrInvalidSort):
		return huma.Error422UnprocessableEntity(
			"Invalid sort order",
			&huma.ErrorDetail{Location: "sort", Message: err.Error()},
		)
	case errors.Is(err, media.ErrInvalidSavedSearch):
		return huma.Error422UnprocessableEntity(
			"Invalid saved search",
			&huma.ErrorDetail{Location: "body", Message: err.Error()},
		)
	case errors.Is(err, media.ErrInvalidBatch):
		return huma.Error422UnprocessableEntity(
			"Invalid batch request",
			&huma.ErrorDetail{Location: "body", Message: err.Error()},
		)
	default:
		logger.Error("media operation failed", "error", err)
		return huma.Error500InternalServerError("Media operation failed")
	}
}
