package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/yasamari/tan/backend/internal/config"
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
	default:
		logger.Error("failed to upload image", "error", err)
		return huma.Error500InternalServerError("Failed to store uploaded image")
	}
}
