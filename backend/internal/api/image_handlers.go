package api

import (
	"context"
	"log/slog"
	"mime"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/yasamari/tan/backend/internal/media"
)

type ListImagesInput struct {
	Tags        []string `query:"tags,explode" nullable:"false" doc:"Filter images having all of these tags (AND)"`
	ExcludeTags []string `query:"exclude_tags,explode" nullable:"false" doc:"Exclude images having any of these tags (NOT)"`
	Query       string   `query:"q" maxLength:"200" doc:"Substring search across filename and active tag names"`
	Tagged      string   `query:"tagged" enum:"all,tagged,untagged" default:"all" doc:"Filter by tagging status"`
	Sort        string   `query:"sort" enum:"newest,oldest,largest,filename" default:"newest" doc:"Sort order"`
	Cursor      string   `query:"cursor" doc:"Opaque pagination cursor"`
	Limit       int      `query:"limit" minimum:"1" maximum:"120" default:"60" doc:"Maximum items per page"`
}

type ListImagesOutput struct {
	Body struct {
		Items      []ImageSummaryResponse `json:"items" nullable:"false" doc:"Matching library images"`
		NextCursor string                 `json:"next_cursor,omitempty" doc:"Opaque cursor for fetching the next page"`
		TotalCount int64                  `json:"total_count" doc:"Total count of matching images"`
	}
}

type ImageIDInput struct {
	ID string `path:"id" format:"uuid" doc:"Image ID"`
}

type GetImageOutput struct {
	Body ImageDetailResponse
}

type GetImageFileInput struct {
	ID       string `path:"id" format:"uuid" doc:"Image ID"`
	Variant  string `query:"variant" enum:"thumbnail,preview,original" default:"preview" doc:"Image derivative or original"`
	Download bool   `query:"download" default:"false" doc:"Whether to serve as an attachment download"`
}

type ListSimilarImagesInput struct {
	ID    string `path:"id" format:"uuid" doc:"Source image ID"`
	Limit int    `query:"limit" minimum:"1" maximum:"48" default:"16" doc:"Maximum similar images to return"`
}

type SimilarImageResponse struct {
	ImageSummaryResponse
	Similarity float64 `json:"similarity" doc:"Cosine similarity score in [0, 1]"`
}

type ListSimilarImagesOutput struct {
	Body struct {
		Items        []SimilarImageResponse `json:"items" nullable:"false" doc:"Visually similar artworks ordered by similarity"`
		HasEmbedding bool                   `json:"has_embedding" doc:"Whether the source image has an embedding vector"`
	}
}

type AddImageTagInput struct {
	ID   string `path:"id" format:"uuid" doc:"Image ID"`
	Body struct {
		Name     string `json:"name" minLength:"1" maxLength:"200" doc:"Tag name"`
		Category string `json:"category,omitempty" enum:"general,character,copyright,style,artist,meta,rating" doc:"Optional tag category"`
	}
}

type RemoveImageTagInput struct {
	ID    string `path:"id" format:"uuid" doc:"Image ID"`
	TagID int64  `path:"tag_id" minimum:"1" doc:"Target tag ID"`
}

type ImageTagsOutput struct {
	Body struct {
		Tags []ImageTagResponse `json:"tags" nullable:"false" doc:"Updated active tags attached to the artwork"`
	}
}

func registerImageRoutes(group *huma.Group, mediaSvc MediaService, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}

	huma.Register(group, huma.Operation{
		OperationID: "listImages",
		Method:      http.MethodGet,
		Path:        "/images",
		Summary:     "List library images",
		Description: "Lists library images with tag AND/NOT filtering, text search, sorting, and keyset cursor pagination.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *ListImagesInput) (*ListImagesOutput, error) {
		if mediaSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Media storage service unavailable")
		}
		page, nextCursor, err := mediaSvc.ListImages(ctx, media.ListImagesParams{
			Tags:        input.Tags,
			ExcludeTags: input.ExcludeTags,
			Query:       input.Query,
			Tagged:      input.Tagged,
			Sort:        input.Sort,
			Cursor:      input.Cursor,
			Limit:       input.Limit,
		})
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		items := make([]ImageSummaryResponse, 0, len(page.Items))
		for _, item := range page.Items {
			items = append(items, toImageSummaryResponse(item))
		}

		out := &ListImagesOutput{}
		out.Body.Items = items
		out.Body.NextCursor = nextCursor
		out.Body.TotalCount = page.TotalCount
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "getImage",
		Method:      http.MethodGet,
		Path:        "/images/{id}",
		Summary:     "Get artwork detail",
		Description: "Returns full metadata, variants, active tags, embedding presence, and delete permission for an artwork.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *ImageIDInput) (*GetImageOutput, error) {
		if mediaSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Media storage service unavailable")
		}
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		detail, err := mediaSvc.GetImageDetail(ctx, imageID, authCtx.User.ID, authCtx.User.Role)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		variants := make([]ImageVariantResponse, 0, len(detail.Variants))
		for _, v := range detail.Variants {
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

		return &GetImageOutput{
			Body: ImageDetailResponse{
				ID:               detail.Image.ID.String(),
				OriginalFilename: detail.Image.OriginalFilename,
				MimeType:         detail.Image.MimeType,
				SizeBytes:        detail.Image.SizeBytes,
				SHA256:           detail.Image.SHA256,
				Width:            detail.Image.Width,
				Height:           detail.Image.Height,
				ThumbHash:        detail.Image.ThumbHash,
				CreatedAt:        detail.Image.CreatedAt,
				UploadedBy:       detail.UploaderUsername,
				CanDelete:        detail.CanDelete,
				HasEmbedding:     detail.HasEmbedding,
				Variants:         variants,
				Tags:             toImageTagResponses(detail.Tags),
			},
		}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "getImageFile",
		Method:      http.MethodGet,
		Path:        "/images/{id}/file",
		Summary:     "Stream image file",
		Description: "Streams a thumbnail, preview, or original image file with ETag caching and range support.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *GetImageFileInput) (*huma.StreamResponse, error) {
		if mediaSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Media storage service unavailable")
		}
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		opened, err := mediaSvc.OpenImageFile(ctx, imageID, input.Variant)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		return &huma.StreamResponse{
			Body: func(humaCtx huma.Context) {
				defer func() { _ = opened.Reader.Close() }()
				req, w := humago.Unwrap(humaCtx)
				w.Header().Set("Content-Type", opened.MimeType)
				w.Header().Set("ETag", opened.ETag)
				switch {
				case opened.IsFallback:
					w.Header().Set("Cache-Control", "private, no-cache")
				case opened.IsOriginal:
					w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
				default:
					w.Header().Set("Cache-Control", "private, max-age=86400")
				}
				if input.Download {
					disp := mime.FormatMediaType("attachment", map[string]string{"filename": opened.Filename})
					if disp != "" {
						w.Header().Set("Content-Disposition", disp)
					}
				} else {
					w.Header().Set("Content-Disposition", "inline")
				}
				http.ServeContent(w, req, opened.Filename, opened.ModTime, opened.Reader)
			},
		}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "deleteImage",
		Method:        http.MethodDelete,
		Path:          "/images/{id}",
		Summary:       "Delete artwork",
		Description:   "Deletes an image owned by the authenticated user (or any image for administrators).",
		Tags:          []string{"Images"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *ImageIDInput) (*struct{}, error) {
		if mediaSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Media storage service unavailable")
		}
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		if err := mediaSvc.DeleteImage(ctx, imageID, authCtx.User.ID, authCtx.User.Role); err != nil {
			return nil, mapMediaError(logger, err)
		}
		return nil, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "listSimilarImages",
		Method:      http.MethodGet,
		Path:        "/images/{id}/similar",
		Summary:     "List visually similar artworks",
		Description: "Finds visually similar images using stored embedding vectors.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *ListSimilarImagesInput) (*ListSimilarImagesOutput, error) {
		if mediaSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Media storage service unavailable")
		}
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		items, hasEmbedding, err := mediaSvc.ListSimilarImages(ctx, imageID, input.Limit)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		outItems := make([]SimilarImageResponse, 0, len(items))
		for _, item := range items {
			outItems = append(outItems, SimilarImageResponse{
				ImageSummaryResponse: toImageSummaryResponse(item.LibraryImageItem),
				Similarity:           item.Similarity,
			})
		}

		out := &ListSimilarImagesOutput{}
		out.Body.Items = outItems
		out.Body.HasEmbedding = hasEmbedding
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "addImageTag",
		Method:      http.MethodPost,
		Path:        "/images/{id}/tags",
		Summary:     "Add tag to artwork",
		Description: "Manually attaches a tag to an artwork and returns the updated active tags.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *AddImageTagInput) (*ImageTagsOutput, error) {
		if mediaSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Media storage service unavailable")
		}
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		tags, err := mediaSvc.AddImageTag(ctx, imageID, input.Body.Name, input.Body.Category)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		out := &ImageTagsOutput{}
		out.Body.Tags = toImageTagResponses(tags)
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "removeImageTag",
		Method:      http.MethodDelete,
		Path:        "/images/{id}/tags/{tag_id}",
		Summary:     "Remove tag from artwork",
		Description: "Suppresses a tag on an artwork (recording a manual tombstone) and returns the updated active tags.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *RemoveImageTagInput) (*ImageTagsOutput, error) {
		if mediaSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Media storage service unavailable")
		}
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		tags, err := mediaSvc.RemoveImageTag(ctx, imageID, input.TagID)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		out := &ImageTagsOutput{}
		out.Body.Tags = toImageTagResponses(tags)
		return out, nil
	})
}
