package api

import (
	"context"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/yasamari/tan/backend/internal/media"
)

type ListImagesInput struct {
	Tags          []string `query:"tags,explode" nullable:"false" doc:"Filter images having all of these tags (AND)"`
	ExcludeTags   []string `query:"exclude_tags,explode" nullable:"false" doc:"Exclude images having any of these tags (NOT)"`
	Query         string   `query:"q" maxLength:"200" doc:"Search across filename, tags, post title/caption, and author name/handle"`
	Tagged        string   `query:"tagged" enum:"all,tagged,untagged" default:"all" doc:"Filter by tagging status"`
	FavoritesOnly bool     `query:"favorites_only" default:"false" doc:"Only include favorited artworks"`
	SafeMode      bool     `query:"safe_mode" default:"false" doc:"Only include general-rated (rating:g) artworks"`
	Sort          string   `query:"sort" enum:"newest,oldest,posted_newest,posted_oldest,favorited_newest,largest,filename,shuffle" default:"newest" doc:"Sort order"`
	Seed          string   `query:"seed" maxLength:"64" doc:"Deterministic seed for shuffle sort order"`
	Cursor        string   `query:"cursor" doc:"Opaque pagination cursor"`
	Limit         int      `query:"limit" minimum:"1" maximum:"120" default:"60" doc:"Maximum items per page"`
}

type ListArtworksOutput struct {
	Body struct {
		Items      []ArtworkSummaryResponse `json:"items" nullable:"false" doc:"Matching library artworks"`
		NextCursor string                   `json:"next_cursor,omitempty" doc:"Opaque cursor for fetching the next page"`
	}
}

type ListImagesOutput struct {
	Body struct {
		Items      []ImageSummaryResponse `json:"items" nullable:"false" doc:"Matching individual library images"`
		NextCursor string                 `json:"next_cursor,omitempty" doc:"Opaque cursor for fetching the next page"`
	}
}

type ImageIDInput struct {
	ID string `path:"id" format:"uuid" doc:"Image ID"`
}

type GetArtworkOutput struct {
	Body ArtworkDetailResponse
}

type GetImageFileInput struct {
	ID       string `path:"id" format:"uuid" doc:"Image ID"`
	Variant  string `query:"variant" enum:"thumbnail,preview,original" default:"preview" doc:"Image derivative or original"`
	Download bool   `query:"download" default:"false" doc:"Whether to serve as an attachment download"`
}

type ListSimilarImagesInput struct {
	ID       string `path:"id" format:"uuid" doc:"Source image ID"`
	Limit    int    `query:"limit" minimum:"1" maximum:"48" default:"16" doc:"Maximum similar images to return"`
	SafeMode bool   `query:"safe_mode" default:"false" doc:"Only include general-rated (rating:g) artworks"`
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

type ImageFavoriteResponse struct {
	IsFavorite  bool       `json:"is_favorite" doc:"Whether the image is currently marked as favorite"`
	FavoritedAt *time.Time `json:"favorited_at,omitempty" doc:"Timestamp when marked as favorite"`
}

type ImageFavoriteOutput struct {
	Body ImageFavoriteResponse
}

func registerImageRoutes(
	group *huma.Group,
	imageSvc ImageService,
	librarySvc LibraryService,
	tagSvc TagService,
	logger *slog.Logger,
) {
	huma.Register(group, huma.Operation{
		OperationID: "listArtworks",
		Method:      http.MethodGet,
		Path:        "/artworks",
		Summary:     "List library artworks",
		Description: "Lists post-grouped library artworks (ordered pages and linked source posts) with tag AND/NOT filtering, text search, sorting, and keyset cursor pagination.",
		Tags:        []string{"Artworks"},
	}, func(ctx context.Context, input *ListImagesInput) (*ListArtworksOutput, error) {
		page, nextCursor, err := librarySvc.ListArtworks(ctx, media.ListImagesParams{
			Tags:          input.Tags,
			ExcludeTags:   input.ExcludeTags,
			Query:         input.Query,
			Tagged:        input.Tagged,
			FavoritesOnly: input.FavoritesOnly,
			SafeMode:      input.SafeMode,
			Sort:          input.Sort,
			Seed:          input.Seed,
			Cursor:        input.Cursor,
			Limit:         input.Limit,
		})
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		items := make([]ArtworkSummaryResponse, 0, len(page.Items))
		for _, item := range page.Items {
			pages := make([]ArtworkPageSummaryResponse, 0, len(item.Pages))
			for _, p := range item.Pages {
				pages = append(pages, toArtworkPageSummaryResponse(p))
			}
			items = append(items, ArtworkSummaryResponse{
				ID:    item.ID.String(),
				Pages: pages,
				Posts: toArtworkPostResponses(item.Posts),
			})
		}

		out := &ListArtworksOutput{}
		out.Body.Items = items
		out.Body.NextCursor = nextCursor
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "getArtwork",
		Method:      http.MethodGet,
		Path:        "/artworks/{id}",
		Summary:     "Get artwork detail",
		Description: "Returns full metadata, variants, active tags, embedding presence, validation summary, and linked source posts for every page of an artwork.",
		Tags:        []string{"Artworks"},
	}, func(ctx context.Context, input *ImageIDInput) (*GetArtworkOutput, error) {
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		detail, err := imageSvc.GetArtworkDetail(ctx, imageID)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		pages := make([]ArtworkPageDetailResponse, 0, len(detail.Pages))
		for _, p := range detail.Pages {
			pages = append(pages, toArtworkPageDetailResponse(p))
		}

		return &GetArtworkOutput{
			Body: ArtworkDetailResponse{
				ID:    detail.ID.String(),
				Pages: pages,
				Posts: toArtworkPostResponses(detail.Posts),
			},
		}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "listImages",
		Method:      http.MethodGet,
		Path:        "/images",
		Summary:     "List individual library images",
		Description: "Lists individual library images (flat, ungrouped) with tag AND/NOT filtering, text search, sorting, and keyset cursor pagination.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *ListImagesInput) (*ListImagesOutput, error) {
		page, nextCursor, err := librarySvc.ListImages(ctx, media.ListImagesParams{
			Tags:          input.Tags,
			ExcludeTags:   input.ExcludeTags,
			Query:         input.Query,
			Tagged:        input.Tagged,
			FavoritesOnly: input.FavoritesOnly,
			SafeMode:      input.SafeMode,
			Sort:          input.Sort,
			Seed:          input.Seed,
			Cursor:        input.Cursor,
			Limit:         input.Limit,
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
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "getImageFile",
		Method:      http.MethodGet,
		Path:        "/images/{id}/file",
		Summary:     "Stream image file",
		Description: "Streams a thumbnail, preview, or original image file with ETag caching and range support.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *GetImageFileInput) (*huma.StreamResponse, error) {
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		opened, err := imageSvc.OpenImageFile(ctx, imageID, input.Variant)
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
		Summary:       "Move artwork to trash",
		Description:   "Soft-deletes an artwork by moving it to the trash.",
		Tags:          []string{"Images"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *ImageIDInput) (*struct{}, error) {
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		if err := imageSvc.DeleteImage(ctx, imageID); err != nil {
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
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		result, err := librarySvc.ListSimilarImages(ctx, imageID, input.Limit, input.SafeMode)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		outItems := make([]SimilarImageResponse, 0, len(result.Items))
		for _, item := range result.Items {
			outItems = append(outItems, SimilarImageResponse{
				ImageSummaryResponse: toImageSummaryResponse(item.ImageSummary),
				Similarity:           item.Similarity,
			})
		}

		out := &ListSimilarImagesOutput{}
		out.Body.Items = outItems
		out.Body.HasEmbedding = result.HasEmbedding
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
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		tags, err := tagSvc.AddImageTag(ctx, imageID, input.Body.Name, input.Body.Category)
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
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		tags, err := tagSvc.RemoveImageTag(ctx, imageID, input.TagID)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		out := &ImageTagsOutput{}
		out.Body.Tags = toImageTagResponses(tags)
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "favoriteImage",
		Method:      http.MethodPut,
		Path:        "/images/{id}/favorite",
		Summary:     "Mark artwork as favorite",
		Description: "Idempotently marks an artwork image as favorite.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *ImageIDInput) (*ImageFavoriteOutput, error) {
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		favoritedAt, err := imageSvc.SetFavorite(ctx, imageID, true)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		return &ImageFavoriteOutput{
			Body: ImageFavoriteResponse{
				IsFavorite:  true,
				FavoritedAt: favoritedAt,
			},
		}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "unfavoriteImage",
		Method:      http.MethodDelete,
		Path:        "/images/{id}/favorite",
		Summary:     "Unmark artwork as favorite",
		Description: "Idempotently removes an artwork image from favorites.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *ImageIDInput) (*ImageFavoriteOutput, error) {
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		if _, err := imageSvc.SetFavorite(ctx, imageID, false); err != nil {
			return nil, mapMediaError(logger, err)
		}
		return &ImageFavoriteOutput{
			Body: ImageFavoriteResponse{
				IsFavorite: false,
			},
		}, nil
	})
}
