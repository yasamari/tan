package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/yasamari/tan/backend/internal/media"
)

type ListTagsInput struct {
	Query          string   `query:"q" maxLength:"200" doc:"Substring filter on tag name (spaces match underscores)"`
	Names          []string `query:"names,explode" nullable:"false" doc:"Filter by exact canonical tag names"`
	Category       string   `query:"category" enum:"general,character,copyright,style,artist,meta,rating" doc:"Filter by tag category"`
	Sort           string `query:"sort" enum:"count,name,recent" default:"count" doc:"Sort order"`
	OnlyUsed       bool   `query:"only_used" default:"true" doc:"Only include tags currently attached to at least one image"`
	IncludeSamples bool   `query:"include_samples" default:"false" doc:"Include up to 4 recent sample image IDs per tag"`
	SafeMode       bool   `query:"safe_mode" default:"false" doc:"Only include general-rated (rating:g) sample images"`
	Limit          int    `query:"limit" minimum:"1" maximum:"100" default:"50" doc:"Maximum tags per page"`
	Offset         int    `query:"offset" minimum:"0" default:"0" doc:"Pagination offset"`
}

type TagSampleImageResponse struct {
	ID        string  `json:"id" format:"uuid" doc:"Sample image ID"`
	ThumbHash *string `json:"thumbhash,omitempty" doc:"Base64-encoded ThumbHash placeholder if generated"`
}

type TagSummaryResponse struct {
	ID             int64                    `json:"id" doc:"Tag ID"`
	Name           string                   `json:"name" doc:"Canonical tag name"`
	Category       string                   `json:"category" doc:"Tag category"`
	ImageCount     int64                    `json:"image_count" doc:"Active image count"`
	Translations   map[string]string        `json:"translations,omitempty" doc:"Display translations keyed by language code"`
	SampleImageIDs []string                 `json:"sample_image_ids" nullable:"false" doc:"Up to 4 sample image IDs"`
	SampleImages   []TagSampleImageResponse `json:"sample_images" nullable:"false" doc:"Up to 4 sample images with optional ThumbHash placeholders"`
	CreatedAt      time.Time                `json:"created_at" doc:"Creation timestamp"`
	UpdatedAt      time.Time                `json:"updated_at" doc:"Last updated timestamp"`
}

type ListTagsOutput struct {
	Body struct {
		Items          []TagSummaryResponse `json:"items" nullable:"false" doc:"Matching tags"`
		TotalCount     int64                `json:"total_count" doc:"Total matching tags"`
		CategoryCounts map[string]int64     `json:"category_counts" doc:"Matching tag counts per category"`
		HasMore        bool                 `json:"has_more" doc:"Whether more tags are available after this page"`
	}
}

type UpdateTagInput struct {
	ID   int64 `path:"id" minimum:"1" doc:"Tag ID"`
	Body struct {
		Category string `json:"category" enum:"general,character,copyright,style,artist,meta,rating" doc:"New tag category"`
	}
}

type TagResponse struct {
	ID        int64     `json:"id" doc:"Tag ID"`
	Name      string    `json:"name" doc:"Canonical tag name"`
	Category  string    `json:"category" doc:"Tag category"`
	CreatedAt time.Time `json:"created_at" doc:"Creation timestamp"`
	UpdatedAt time.Time `json:"updated_at" doc:"Last updated timestamp"`
}

type UpdateTagOutput struct {
	Body TagResponse
}

func registerTagRoutes(group *huma.Group, tagSvc TagService, logger *slog.Logger) {

	huma.Register(group, huma.Operation{
		OperationID: "listTags",
		Method:      http.MethodGet,
		Path:        "/tags",
		Summary:     "List tags",
		Description: "Lists tags with search, category filtering, active usage counts, category breakdown, and optional sample image IDs.",
		Tags:        []string{"Tags"},
	}, func(ctx context.Context, input *ListTagsInput) (*ListTagsOutput, error) {

		res, err := tagSvc.ListTags(ctx, media.TagListFilter{
			Query:          input.Query,
			Names:          input.Names,
			Category:       input.Category,
			Sort:           input.Sort,
			OnlyUsed:       input.OnlyUsed,
			IncludeSamples: input.IncludeSamples,
			SafeMode:       input.SafeMode,
			Limit:          input.Limit,
			Offset:         input.Offset,
		})
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		items := make([]TagSummaryResponse, 0, len(res.Items))
		for _, item := range res.Items {
			samples := make([]string, 0, len(item.SampleImageIDs))
			for _, id := range item.SampleImageIDs {
				samples = append(samples, id.String())
			}
			sampleImages := make([]TagSampleImageResponse, 0, len(item.SampleImages))
			for _, sample := range item.SampleImages {
				sampleImages = append(sampleImages, TagSampleImageResponse{
					ID:        sample.ID.String(),
					ThumbHash: sample.ThumbHash,
				})
			}
			items = append(items, TagSummaryResponse{
				ID:             item.ID,
				Name:           item.Name,
				Category:       item.Category,
				ImageCount:     item.ImageCount,
				Translations:   item.Translations,
				SampleImageIDs: samples,
				SampleImages:   sampleImages,
				CreatedAt:      item.CreatedAt,
				UpdatedAt:      item.UpdatedAt,
			})
		}

		out := &ListTagsOutput{}
		out.Body.Items = items
		out.Body.TotalCount = res.TotalCount
		out.Body.CategoryCounts = res.CategoryCounts
		out.Body.HasMore = res.HasMore
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "updateTag",
		Method:      http.MethodPatch,
		Path:        "/tags/{id}",
		Summary:     "Update tag category",
		Description: "Changes the category of a canonical tag.",
		Tags:        []string{"Tags"},
	}, func(ctx context.Context, input *UpdateTagInput) (*UpdateTagOutput, error) {

		updated, err := tagSvc.UpdateTagCategory(ctx, input.ID, input.Body.Category)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		return &UpdateTagOutput{
			Body: TagResponse{
				ID:        updated.ID,
				Name:      updated.Name,
				Category:  updated.Category,
				CreatedAt: updated.CreatedAt,
				UpdatedAt: updated.UpdatedAt,
			},
		}, nil
	})
}
