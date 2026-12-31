package api

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/media"
)

type BatchImageIDsInput struct {
	Body struct {
		ImageIDs []string `json:"image_ids" minItems:"1" maxItems:"500" nullable:"false" doc:"Target image UUIDs"`
	}
}

type BatchFavoriteImagesInput struct {
	Body struct {
		ImageIDs []string `json:"image_ids" minItems:"1" maxItems:"500" nullable:"false" doc:"Target image UUIDs"`
		Favorite bool     `json:"favorite" doc:"True to favorite, false to unfavorite"`
	}
}

type BatchFavoriteImagesOutput struct {
	Body struct {
		UpdatedCount int64 `json:"updated_count" doc:"Number of active images updated"`
	}
}

type BatchAddTagItem struct {
	Name     string `json:"name" minLength:"1" maxLength:"200" doc:"Tag name"`
	Category string `json:"category,omitempty" enum:"general,character,copyright,style,artist,meta,rating" doc:"Optional tag category"`
}

type BatchUpdateImageTagsInput struct {
	Body struct {
		ImageIDs   []string          `json:"image_ids" minItems:"1" maxItems:"500" nullable:"false" doc:"Target image UUIDs"`
		AddTags    []BatchAddTagItem `json:"add_tags,omitempty" maxItems:"100" doc:"Tags to attach manually across selected images"`
		RemoveTags []string          `json:"remove_tags,omitempty" maxItems:"100" doc:"Tag names to remove and suppress across selected images"`
	}
}

type BatchUpdateImageTagsOutput struct {
	Body struct {
		UpdatedCount int64 `json:"updated_count" doc:"Number of active images processed"`
	}
}

type BatchTrashImagesOutput struct {
	Body struct {
		TrashedCount int64 `json:"trashed_count" doc:"Number of active images moved to trash"`
	}
}

type BatchRetagImagesOutput struct {
	Body struct {
		EnqueuedCount int64 `json:"enqueued_count" doc:"Number of active images enqueued for tagging"`
	}
}

type BatchRestoreImagesOutput struct {
	Body struct {
		RestoredCount int64 `json:"restored_count" doc:"Number of trashed images restored"`
	}
}

type BatchPermanentlyDeleteImagesOutput struct {
	Body struct {
		DeletedCount int64 `json:"deleted_count" doc:"Number of trashed images permanently deleted"`
	}
}

func parseUUIDListBody(rawIDs []string, fieldName string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(rawIDs))
	for i, raw := range rawIDs {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(
				"Invalid identifier",
				&huma.ErrorDetail{
					Location: fmt.Sprintf("body.%s[%d]", fieldName, i),
					Message:  "Must be a valid UUID",
				},
			)
		}
		ids = append(ids, parsed)
	}
	return ids, nil
}

func registerBatchRoutes(
	group *huma.Group,
	imageSvc ImageService,
	tagSvc TagService,
	logger *slog.Logger,
) {
	huma.Register(group, huma.Operation{
		OperationID: "batchFavoriteImages",
		Method:      http.MethodPost,
		Path:        "/images/batch/favorite",
		Summary:     "Batch favorite or unfavorite artworks",
		Description: "Marks or unmarks multiple active images as favorites.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *BatchFavoriteImagesInput) (*BatchFavoriteImagesOutput, error) {
		ids, err := parseUUIDListBody(input.Body.ImageIDs, "image_ids")
		if err != nil {
			return nil, err
		}
		count, err := imageSvc.BatchSetFavorite(ctx, ids, input.Body.Favorite)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		out := &BatchFavoriteImagesOutput{}
		out.Body.UpdatedCount = count
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "batchUpdateImageTags",
		Method:      http.MethodPost,
		Path:        "/images/batch/tags",
		Summary:     "Batch add or remove tags on artworks",
		Description: "Atomically attaches manual tags and/or removes and suppresses tags across multiple active images.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *BatchUpdateImageTagsInput) (*BatchUpdateImageTagsOutput, error) {
		ids, err := parseUUIDListBody(input.Body.ImageIDs, "image_ids")
		if err != nil {
			return nil, err
		}
		addTags := make([]media.BatchAddTag, 0, len(input.Body.AddTags))
		for _, item := range input.Body.AddTags {
			addTags = append(addTags, media.BatchAddTag{
				Name:     item.Name,
				Category: item.Category,
			})
		}
		count, err := tagSvc.BatchUpdateImageTags(ctx, ids, addTags, input.Body.RemoveTags)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		out := &BatchUpdateImageTagsOutput{}
		out.Body.UpdatedCount = count
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "batchTrashImages",
		Method:      http.MethodPost,
		Path:        "/images/batch/trash",
		Summary:     "Batch move artworks to trash",
		Description: "Soft-deletes multiple active images by moving them to the trash.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *BatchImageIDsInput) (*BatchTrashImagesOutput, error) {
		ids, err := parseUUIDListBody(input.Body.ImageIDs, "image_ids")
		if err != nil {
			return nil, err
		}
		count, err := imageSvc.BatchTrashImages(ctx, ids)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		out := &BatchTrashImagesOutput{}
		out.Body.TrashedCount = count
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "batchRetagImages",
		Method:      http.MethodPost,
		Path:        "/images/batch/retag",
		Summary:     "Batch enqueue tagger jobs for artworks",
		Description: "Enqueues Danbooru auto-tagging and embedding extraction jobs for multiple active images.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *BatchImageIDsInput) (*BatchRetagImagesOutput, error) {
		ids, err := parseUUIDListBody(input.Body.ImageIDs, "image_ids")
		if err != nil {
			return nil, err
		}
		count, err := imageSvc.BatchRetagImages(ctx, ids)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		out := &BatchRetagImagesOutput{}
		out.Body.EnqueuedCount = count
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "batchDownloadImages",
		Method:      http.MethodPost,
		Path:        "/images/batch/download",
		Summary:     "Stream ZIP archive of original artworks",
		Description: "Streams an uncompressed ZIP archive containing the original files of the requested active images.",
		Tags:        []string{"Images"},
	}, func(ctx context.Context, input *BatchImageIDsInput) (*huma.StreamResponse, error) {
		ids, err := parseUUIDListBody(input.Body.ImageIDs, "image_ids")
		if err != nil {
			return nil, err
		}
		entries, err := imageSvc.PrepareImagesArchive(ctx, ids)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		return &huma.StreamResponse{
			Body: func(humaCtx huma.Context) {
				req, w := humago.Unwrap(humaCtx)
				rc := http.NewResponseController(w)
				_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Minute))

				filename := fmt.Sprintf("tan-artworks-%s.zip", time.Now().UTC().Format("20060102-150405"))
				w.Header().Set("Content-Type", "application/zip")
				w.Header().Set("Cache-Control", "private, no-store")
				if disp := mime.FormatMediaType("attachment", map[string]string{"filename": filename}); disp != "" {
					w.Header().Set("Content-Disposition", disp)
				}
				w.WriteHeader(http.StatusOK)
				if err := imageSvc.WriteImagesZip(req.Context(), w, entries); err != nil && logger != nil {
					logger.Warn("batch zip download stream interrupted", "error", err)
				}
			},
		}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "batchRestoreImages",
		Method:      http.MethodPost,
		Path:        "/trash/images/batch/restore",
		Summary:     "Batch restore trashed artworks",
		Description: "Restores multiple soft-deleted images from the trash back to the active library.",
		Tags:        []string{"Trash"},
	}, func(ctx context.Context, input *BatchImageIDsInput) (*BatchRestoreImagesOutput, error) {
		ids, err := parseUUIDListBody(input.Body.ImageIDs, "image_ids")
		if err != nil {
			return nil, err
		}
		count, err := imageSvc.BatchRestoreImages(ctx, ids)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		out := &BatchRestoreImagesOutput{}
		out.Body.RestoredCount = count
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "batchPermanentlyDeleteImages",
		Method:      http.MethodPost,
		Path:        "/trash/images/batch/delete",
		Summary:     "Batch permanently delete trashed artworks",
		Description: "Permanently deletes multiple trashed images, orphaned posts, and associated storage files.",
		Tags:        []string{"Trash"},
	}, func(ctx context.Context, input *BatchImageIDsInput) (*BatchPermanentlyDeleteImagesOutput, error) {
		ids, err := parseUUIDListBody(input.Body.ImageIDs, "image_ids")
		if err != nil {
			return nil, err
		}
		count, err := imageSvc.BatchPermanentlyDeleteImages(ctx, ids)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}
		out := &BatchPermanentlyDeleteImagesOutput{}
		out.Body.DeletedCount = count
		return out, nil
	})
}
