package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/storage"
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
	ThumbHash        *string   `json:"thumbhash,omitempty" doc:"Base64-encoded ThumbHash placeholder if generated"`
	CreatedAt        time.Time `json:"created_at" doc:"Upload timestamp"`
	HasThumbnail     bool      `json:"has_thumbnail" doc:"Whether a WebP thumbnail variant is available"`
	HasPreview       bool      `json:"has_preview" doc:"Whether a WebP preview variant is available"`
	ThumbnailWidth   *int      `json:"thumbnail_width,omitempty" doc:"Thumbnail width in pixels if generated"`
	ThumbnailHeight  *int      `json:"thumbnail_height,omitempty" doc:"Thumbnail height in pixels if generated"`
	TagCount         int       `json:"tag_count" doc:"Count of active tags attached to this image"`
	Rating           *string   `json:"rating,omitempty" doc:"Primary rating tag if assigned"`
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
	TagID      int64     `json:"tag_id" doc:"Canonical tag ID"`
	Name       string    `json:"name" doc:"Canonical tag name"`
	Category   string    `json:"category" doc:"Tag category"`
	Source     string    `json:"source" doc:"Assignment source (auto or manual_added)"`
	Confidence *float32  `json:"confidence,omitempty" doc:"Model confidence score when auto-tagged"`
	CreatedAt  time.Time `json:"created_at" doc:"Tag assignment creation timestamp"`
	UpdatedAt  time.Time `json:"updated_at" doc:"Tag assignment update timestamp"`
}

// ImageDetailResponse represents full metadata, variants, and tags for a single artwork.
type ImageDetailResponse struct {
	ID               string                 `json:"id" format:"uuid" doc:"Image ID"`
	OriginalFilename string                 `json:"original_filename" doc:"Sanitized original filename"`
	MimeType         string                 `json:"mime_type" doc:"Detected MIME type"`
	SizeBytes        int64                  `json:"size_bytes" doc:"Original file size in bytes"`
	SHA256           string                 `json:"sha256" doc:"Hex-encoded SHA-256 digest of the original file"`
	Width            *int                   `json:"width,omitempty" doc:"Image width in pixels if known"`
	Height           *int                   `json:"height,omitempty" doc:"Image height in pixels if known"`
	ThumbHash        *string                `json:"thumbhash,omitempty" doc:"Base64-encoded ThumbHash placeholder if generated"`
	CreatedAt        time.Time              `json:"created_at" doc:"Upload timestamp"`
	UploadedBy       *string                `json:"uploaded_by,omitempty" doc:"Uploader username if available"`
	CanDelete        bool                   `json:"can_delete" doc:"Whether the current user can delete this artwork"`
	HasEmbedding     bool                   `json:"has_embedding" doc:"Whether a visual similarity embedding is stored"`
	Variants         []ImageVariantResponse `json:"variants" nullable:"false" doc:"Available generated image variants"`
	Tags             []ImageTagResponse     `json:"tags" nullable:"false" doc:"Active tags attached to this artwork"`
}

type UploadImageInput struct {
	RawBody huma.MultipartFormFiles[struct {
		File huma.FormFile `form:"file" required:"true" doc:"Image file to upload (PNG, JPEG, WebP, GIF, AVIF, BMP)"`
	}]
}

type UploadImageOutput struct {
	Body ImageResponse
}

func registerMediaRoutes(cfg config.Config, group *huma.Group, mediaSvc MediaService, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}

	maxBodyBytes := cfg.MaxUploadBytes
	if maxBodyBytes <= 0 {
		maxBodyBytes = 50 * 1024 * 1024
	}
	maxBodyBytes += 1 << 20

	huma.Register(group, huma.Operation{
		OperationID:     "uploadImage",
		Method:          http.MethodPost,
		Path:            "/images",
		Summary:         "Upload image",
		Description:     "Uploads an original image file, stores it on local disk, and records its metadata.",
		Tags:            []string{"Images"},
		DefaultStatus:   http.StatusCreated,
		MaxBodyBytes:    maxBodyBytes,
		BodyReadTimeout: 60 * time.Second,
	}, func(ctx context.Context, input *UploadImageInput) (*UploadImageOutput, error) {
		if mediaSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Media storage service unavailable")
		}
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}

		data := input.RawBody.Data()
		if !data.File.IsSet || data.File.File == nil {
			return nil, huma.Error422UnprocessableEntity(
				"Image file is required",
				&huma.ErrorDetail{Location: "body.file", Message: "Please select an image file"},
			)
		}
		defer func() { _ = data.File.Close() }()

		img, err := mediaSvc.Upload(ctx, media.UploadParams{
			UserID:           authCtx.User.ID,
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

func toImageSummaryResponse(item db.LibraryImageItem) ImageSummaryResponse {
	return ImageSummaryResponse{
		ID:               item.ID.String(),
		OriginalFilename: item.OriginalFilename,
		MimeType:         item.MimeType,
		SizeBytes:        item.SizeBytes,
		Width:            item.Width,
		Height:           item.Height,
		ThumbHash:        item.ThumbHash,
		CreatedAt:        item.CreatedAt,
		HasThumbnail:     item.HasThumbnail,
		HasPreview:       item.HasPreview,
		ThumbnailWidth:   item.ThumbnailWidth,
		ThumbnailHeight:  item.ThumbnailHeight,
		TagCount:         item.TagCount,
		Rating:           item.Rating,
	}
}

func toImageTagResponses(tags []db.ImageTagWithDetails) []ImageTagResponse {
	out := make([]ImageTagResponse, 0, len(tags))
	for _, t := range tags {
		out = append(out, ImageTagResponse{
			TagID:      t.TagID,
			Name:       t.Name,
			Category:   t.Category,
			Source:     t.Source,
			Confidence: t.Confidence,
			CreatedAt:  t.CreatedAt,
			UpdatedAt:  t.UpdatedAt,
		})
	}
	return out
}

func mapMediaError(logger *slog.Logger, err error) error {
	switch {
	case errors.Is(err, storage.ErrEmptyFile):
		return huma.Error422UnprocessableEntity(
			"Uploaded file is empty",
			&huma.ErrorDetail{Location: "body.file", Message: "Uploaded file is empty"},
		)
	case errors.Is(err, storage.ErrUnsupportedMediaType):
		return huma.NewError(
			http.StatusUnsupportedMediaType,
			"Unsupported image format (supported: PNG, JPEG, WebP, GIF, AVIF, BMP)",
		)
	case errors.Is(err, storage.ErrInvalidImage):
		return huma.Error422UnprocessableEntity(
			"Invalid or corrupted image file",
			&huma.ErrorDetail{Location: "body.file", Message: "Uploaded file could not be decoded as a valid image"},
		)
	case errors.Is(err, storage.ErrFileTooLarge):
		return huma.NewError(
			http.StatusRequestEntityTooLarge,
			"Uploaded file exceeds maximum allowed size",
		)
	case errors.Is(err, media.ErrNotFound):
		return huma.Error404NotFound("Resource not found")
	case errors.Is(err, media.ErrForbidden):
		return huma.Error403Forbidden("You do not have permission to perform this action")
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
	default:
		logger.Error("media operation failed", "error", err)
		return huma.Error500InternalServerError("Media operation failed")
	}
}
