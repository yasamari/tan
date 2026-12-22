package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// TrashedImageResponse represents a soft-deleted image item in the trash view.
type TrashedImageResponse struct {
	ImageSummaryResponse
	DeletedAt     time.Time `json:"deleted_at" doc:"Timestamp when the image was moved to trash"`
	DeletedReason *string   `json:"deleted_reason,omitempty" doc:"Reason the image was moved to trash (manual, validation_real, validation_not_painting)"`
}

type ListTrashedImagesInput struct {
	Reason string `query:"reason" enum:"all,manual,auto" default:"all" doc:"Filter trashed images by deletion reason"`
	Cursor string `query:"cursor" doc:"Opaque pagination cursor"`
	Limit  int    `query:"limit" minimum:"1" maximum:"120" default:"60" doc:"Maximum items per page"`
}

type ListTrashedImagesOutput struct {
	Body struct {
		Items      []TrashedImageResponse `json:"items" nullable:"false" doc:"Images currently in the trash"`
		TotalCount int64                  `json:"total_count" doc:"Total number of images currently in the trash"`
		NextCursor string                 `json:"next_cursor,omitempty" doc:"Opaque cursor for fetching the next page"`
	}
}

type EmptyTrashOutput struct {
	Body struct {
		DeletedCount int64 `json:"deleted_count" doc:"Number of images permanently deleted"`
	}
}

func registerTrashRoutes(
	group *huma.Group,
	imageSvc ImageService,
	librarySvc LibraryService,
	logger *slog.Logger,
) {
	huma.Register(group, huma.Operation{
		OperationID: "listTrashedImages",
		Method:      http.MethodGet,
		Path:        "/trash/images",
		Summary:     "List trashed images",
		Description: "Lists soft-deleted images currently in the trash ordered by most recently deleted.",
		Tags:        []string{"Trash"},
	}, func(ctx context.Context, input *ListTrashedImagesInput) (*ListTrashedImagesOutput, error) {
		page, nextCursor, err := librarySvc.ListTrashedImages(ctx, input.Reason, input.Cursor, input.Limit)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		items := make([]TrashedImageResponse, 0, len(page.Items))
		for _, item := range page.Items {
			items = append(items, TrashedImageResponse{
				ImageSummaryResponse: toImageSummaryResponse(item.ImageSummary),
				DeletedAt:            item.DeletedAt,
				DeletedReason:        item.DeletedReason,
			})
		}

		out := &ListTrashedImagesOutput{}
		out.Body.Items = items
		out.Body.TotalCount = page.TotalCount
		out.Body.NextCursor = nextCursor
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "restoreImage",
		Method:        http.MethodPost,
		Path:          "/trash/images/{id}/restore",
		Summary:       "Restore trashed image",
		Description:   "Restores a soft-deleted image back to the active library.",
		Tags:          []string{"Trash"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *ImageIDInput) (*struct{}, error) {
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		if err := imageSvc.RestoreImage(ctx, imageID); err != nil {
			return nil, mapMediaError(logger, err)
		}
		return nil, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "permanentlyDeleteImage",
		Method:        http.MethodDelete,
		Path:          "/trash/images/{id}",
		Summary:       "Permanently delete trashed image",
		Description:   "Permanently deletes a trashed image, its database records, and all stored files and variants.",
		Tags:          []string{"Trash"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *ImageIDInput) (*struct{}, error) {
		imageID, err := parseUUIDPathParam(input.ID, "path.id")
		if err != nil {
			return nil, err
		}

		if err := imageSvc.PermanentlyDeleteImage(ctx, imageID); err != nil {
			return nil, mapMediaError(logger, err)
		}
		return nil, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "emptyTrash",
		Method:      http.MethodDelete,
		Path:        "/trash/images",
		Summary:     "Empty trash",
		Description: "Permanently deletes all images currently in the trash along with their stored files and variants.",
		Tags:        []string{"Trash"},
	}, func(ctx context.Context, _ *struct{}) (*EmptyTrashOutput, error) {
		deletedCount, err := imageSvc.EmptyTrash(ctx)
		if err != nil {
			return nil, mapMediaError(logger, err)
		}

		out := &EmptyTrashOutput{}
		out.Body.DeletedCount = deletedCount
		return out, nil
	})
}
