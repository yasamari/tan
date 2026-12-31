package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/yasamari/tan/backend/internal/media"
)

type SavedSearchSampleImageResponse struct {
	ID        string  `json:"id" format:"uuid" doc:"Sample image ID"`
	ThumbHash *string `json:"thumbhash,omitempty" doc:"Base64-encoded ThumbHash placeholder if generated"`
	Rating    *string `json:"rating,omitempty" doc:"Primary rating tag if assigned"`
}

type SavedSearchResponse struct {
	ID            string                           `json:"id" format:"uuid" doc:"Saved search ID"`
	Name          string                           `json:"name" doc:"Display name of the saved search"`
	Tags          []string                         `json:"tags" nullable:"false" doc:"Included normalized tag names (AND)"`
	ExcludeTags   []string                         `json:"exclude_tags" nullable:"false" doc:"Excluded normalized tag names (NOT)"`
	Query         string                           `json:"query" doc:"Free-text search keyword"`
	Tagged        string                           `json:"tagged" doc:"Tagging status filter (all, tagged, untagged)"`
	FavoritesOnly bool                             `json:"favorites_only" doc:"Whether restricted to favorited artworks"`
	GroupBy       string                           `json:"group_by" doc:"Grouping mode (none or post)"`
	Sort          string                           `json:"sort" doc:"Sort mode"`
	Position      int                              `json:"position" doc:"0-based user display order"`
	MatchCount    *int64                           `json:"match_count,omitempty" doc:"Total matching items when include_preview=true"`
	SampleImages  []SavedSearchSampleImageResponse `json:"sample_images,omitempty" doc:"Sample preview images when include_preview=true"`
	CreatedAt     time.Time                        `json:"created_at" doc:"Creation timestamp"`
	UpdatedAt     time.Time                        `json:"updated_at" doc:"Last updated timestamp"`
}

type ListSavedSearchesInput struct {
	IncludePreview bool `query:"include_preview" default:"false" doc:"Include matching counts and sample preview thumbnails"`
	SafeMode       bool `query:"safe_mode" default:"false" doc:"Restrict counts and sample thumbnails to general-rated (rating:g) artworks"`
}

type ListSavedSearchesOutput struct {
	Body struct {
		Items          []SavedSearchResponse `json:"items" nullable:"false" doc:"Ordered saved search presets"`
		FavoritesCount int64                 `json:"favorites_count" doc:"Total active favorited artworks"`
	}
}

type SavedSearchBody struct {
	Name          string   `json:"name" minLength:"1" maxLength:"120" doc:"Display name"`
	Tags          []string `json:"tags,omitempty" maxItems:"100" doc:"Included tag names"`
	ExcludeTags   []string `json:"exclude_tags,omitempty" maxItems:"100" doc:"Excluded tag names"`
	Query         string   `json:"query,omitempty" maxLength:"200" doc:"Free-text keyword query"`
	Tagged        string   `json:"tagged,omitempty" enum:"all,tagged,untagged" default:"all" doc:"Tagging status filter"`
	FavoritesOnly bool     `json:"favorites_only,omitempty" default:"false" doc:"Only include favorited artworks"`
	GroupBy       string   `json:"group_by,omitempty" enum:"none,post" default:"none" doc:"Grouping mode"`
	Sort          string   `json:"sort,omitempty" enum:"newest,oldest,posted_newest,posted_oldest,favorited_newest,largest,filename,shuffle" default:"newest" doc:"Sort mode"`
}

type CreateSavedSearchInput struct {
	Body SavedSearchBody
}

type UpdateSavedSearchInput struct {
	ID   string `path:"id" format:"uuid" doc:"Saved search ID"`
	Body SavedSearchBody
}

type SavedSearchIDInput struct {
	ID string `path:"id" format:"uuid" doc:"Saved search ID"`
}

type SavedSearchOutput struct {
	Body SavedSearchResponse
}

type ReorderSavedSearchesInput struct {
	Body struct {
		IDs []string `json:"ids" minItems:"1" maxItems:"200" nullable:"false" doc:"Ordered saved search UUIDs"`
	}
}

type ReorderSavedSearchesOutput struct {
	Body struct {
		Items []SavedSearchResponse `json:"items" nullable:"false" doc:"Reordered saved search presets"`
	}
}

func toSavedSearchResponse(item media.SavedSearch) SavedSearchResponse {
	tags := item.Tags
	if tags == nil {
		tags = []string{}
	}
	excludeTags := item.ExcludeTags
	if excludeTags == nil {
		excludeTags = []string{}
	}
	var samples []SavedSearchSampleImageResponse
	if item.SampleImages != nil {
		samples = make([]SavedSearchSampleImageResponse, 0, len(item.SampleImages))
		for _, s := range item.SampleImages {
			samples = append(samples, SavedSearchSampleImageResponse{
				ID:        s.ID.String(),
				ThumbHash: s.ThumbHash,
				Rating:    s.Rating,
			})
		}
	}
	return SavedSearchResponse{
		ID:            item.ID.String(),
		Name:          item.Name,
		Tags:          tags,
		ExcludeTags:   excludeTags,
		Query:         item.Query,
		Tagged:        item.Tagged,
		FavoritesOnly: item.FavoritesOnly,
		GroupBy:       item.GroupBy,
		Sort:          item.Sort,
		Position:      item.Position,
		MatchCount:    item.MatchCount,
		SampleImages:  samples,
		CreatedAt:     item.CreatedAt,
		UpdatedAt:     item.UpdatedAt,
	}
}

func toSavedSearchMediaInput(body SavedSearchBody) media.SavedSearchInput {
	return media.SavedSearchInput{
		Name:          body.Name,
		Tags:          body.Tags,
		ExcludeTags:   body.ExcludeTags,
		Query:         body.Query,
		Tagged:        body.Tagged,
		FavoritesOnly: body.FavoritesOnly,
		GroupBy:       body.GroupBy,
		Sort:          body.Sort,
	}
}

func registerSavedSearchRoutes(
	group *huma.Group,
	librarySvc LibraryService,
	logger *slog.Logger,
) {
	huma.Register(group, huma.Operation{
		OperationID: "listSavedSearches",
		Method:      http.MethodGet,
		Path:        "/saved-searches",
		Summary:     "List saved searches",
		Description: "Returns ordered saved search presets (optionally including preview counts and sample thumbnails) along with active favorites count.",
		Tags:        []string{"SavedSearches"},
	}, func(ctx context.Context, input *ListSavedSearchesInput) (*ListSavedSearchesOutput, error) {
		res, err := librarySvc.ListSavedSearches(ctx, input.IncludePreview, input.SafeMode)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		items := make([]SavedSearchResponse, 0, len(res.Items))
		for _, item := range res.Items {
			items = append(items, toSavedSearchResponse(item))
		}
		out := &ListSavedSearchesOutput{}
		out.Body.Items = items
		out.Body.FavoritesCount = res.FavoritesCount
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "createSavedSearch",
		Method:        http.MethodPost,
		Path:          "/saved-searches",
		Summary:       "Create saved search",
		Description:   "Creates a new saved library search preset.",
		Tags:          []string{"SavedSearches"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *CreateSavedSearchInput) (*SavedSearchOutput, error) {
		created, err := librarySvc.CreateSavedSearch(ctx, toSavedSearchMediaInput(input.Body))
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		return &SavedSearchOutput{Body: toSavedSearchResponse(*created)}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "reorderSavedSearches",
		Method:      http.MethodPut,
		Path:        "/saved-searches/order",
		Summary:     "Reorder saved searches",
		Description: "Updates the display order of saved search presets.",
		Tags:        []string{"SavedSearches"},
	}, func(ctx context.Context, input *ReorderSavedSearchesInput) (*ReorderSavedSearchesOutput, error) {
		ids, err := parseUUIDListBody(input.Body.IDs, "ids")
		if err != nil {
			return nil, err
		}
		reordered, err := librarySvc.ReorderSavedSearches(ctx, ids)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		items := make([]SavedSearchResponse, 0, len(reordered))
		for _, item := range reordered {
			items = append(items, toSavedSearchResponse(item))
		}
		out := &ReorderSavedSearchesOutput{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "updateSavedSearch",
		Method:      http.MethodPut,
		Path:        "/saved-searches/{id}",
		Summary:     "Update saved search",
		Description: "Updates the name and filter criteria of an existing saved search preset.",
		Tags:        []string{"SavedSearches"},
	}, func(ctx context.Context, input *UpdateSavedSearchInput) (*SavedSearchOutput, error) {
		id, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		updated, err := librarySvc.UpdateSavedSearch(ctx, id, toSavedSearchMediaInput(input.Body))
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		return &SavedSearchOutput{Body: toSavedSearchResponse(*updated)}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "deleteSavedSearch",
		Method:        http.MethodDelete,
		Path:          "/saved-searches/{id}",
		Summary:       "Delete saved search",
		Description:   "Deletes a saved library search preset.",
		Tags:          []string{"SavedSearches"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *SavedSearchIDInput) (*struct{}, error) {
		id, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}
		if err := librarySvc.DeleteSavedSearch(ctx, id); err != nil {
			return nil, mapMediaError(logger, err)
		}
		return nil, nil
	})
}
