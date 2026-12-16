package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/yasamari/tan/backend/internal/jobs"
)

type AdminJobTaskResponse struct {
	ID           string `json:"id" doc:"Task identifier"`
	ActiveCount  int64  `json:"active_count" doc:"Number of currently running jobs"`
	WaitingCount int64  `json:"waiting_count" doc:"Number of queued/waiting jobs"`
	FailedCount  int64  `json:"failed_count" doc:"Number of failed jobs"`
	Paused       bool   `json:"paused" doc:"Whether this task is paused"`
}

type AdminFailedJobResponse struct {
	ID          int64     `json:"id" doc:"Job ID"`
	TaskID      string    `json:"task_id" doc:"Task identifier"`
	Target      string    `json:"target" doc:"Human-readable target (e.g. original filename)"`
	Error       string    `json:"error" doc:"Latest error message"`
	Trace       string    `json:"trace,omitempty" doc:"Optional panic stack trace"`
	FailedAt    time.Time `json:"failed_at" doc:"Timestamp when the job failed"`
	Attempts    int       `json:"attempts" doc:"Attempts made"`
	MaxAttempts int       `json:"max_attempts" doc:"Maximum configured attempts"`
}

type AdminJobsOverviewOutput struct {
	Body struct {
		Tasks      []AdminJobTaskResponse   `json:"tasks"`
		FailedJobs []AdminFailedJobResponse `json:"failed_jobs"`
	}
}

type AdminTaskPathInput struct {
	TaskID string `path:"task_id" minLength:"1" maxLength:"64" doc:"Background task identifier"`
}

type RunAdminTaskInput struct {
	TaskID string `path:"task_id" minLength:"1" maxLength:"64" doc:"Background task identifier"`
	Body   struct {
		Scope string `json:"scope" enum:"missing,all" doc:"Run scope: missing (only ungenerated) or all (regenerate everything)"`
	}
}

type RunAdminTaskOutput struct {
	Body struct {
		EnqueuedCount int `json:"enqueued_count" doc:"Number of new jobs enqueued"`
	}
}

type AdminTaskOutput struct {
	Body AdminJobTaskResponse
}

type CancelWaitingAdminTaskOutput struct {
	Body struct {
		CancelledCount int `json:"cancelled_count" doc:"Number of waiting jobs cancelled"`
	}
}

type RetryFailedAdminTaskOutput struct {
	Body struct {
		RetriedCount int `json:"retried_count" doc:"Number of failed jobs re-queued"`
	}
}

type ClearFailedAdminTaskOutput struct {
	Body struct {
		DeletedCount int `json:"deleted_count" doc:"Number of failed jobs removed"`
	}
}

type AdminFailedJobIDInput struct {
	ID int64 `path:"id" minimum:"1" doc:"Failed job ID"`
}

func registerAdminRoutes(group *huma.Group, adminSvc jobs.AdminService) {
	huma.Register(group, huma.Operation{
		OperationID: "getAdminJobsOverview",
		Method:      http.MethodGet,
		Path:        "/jobs/overview",
		Summary:     "Get background tasks overview",
		Description: "Returns aggregated status per domain background task and recent failed jobs.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, _ *struct{}) (*AdminJobsOverviewOutput, error) {
		if adminSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Admin job service unavailable")
		}
		overview, err := adminSvc.GetOverview(ctx)
		if err != nil {
			return nil, mapAdminJobError(err)
		}

		tasks := make([]AdminJobTaskResponse, 0, len(overview.Tasks))
		for _, t := range overview.Tasks {
			tasks = append(tasks, toAdminJobTaskResponse(t))
		}
		failed := make([]AdminFailedJobResponse, 0, len(overview.FailedJobs))
		for _, f := range overview.FailedJobs {
			failed = append(failed, AdminFailedJobResponse{
				ID:          f.ID,
				TaskID:      f.TaskID,
				Target:      f.Target,
				Error:       f.Error,
				Trace:       f.Trace,
				FailedAt:    f.FailedAt,
				Attempts:    f.Attempts,
				MaxAttempts: f.MaxAttempts,
			})
		}

		out := &AdminJobsOverviewOutput{}
		out.Body.Tasks = tasks
		out.Body.FailedJobs = failed
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "runAdminJobTask",
		Method:      http.MethodPost,
		Path:        "/jobs/tasks/{task_id}/run",
		Summary:     "Run background task",
		Description: "Enqueues background jobs for missing targets or all targets.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, input *RunAdminTaskInput) (*RunAdminTaskOutput, error) {
		if adminSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Admin job service unavailable")
		}
		count, err := adminSvc.RunTask(ctx, input.TaskID, input.Body.Scope)
		if err != nil {
			return nil, mapAdminJobError(err)
		}
		out := &RunAdminTaskOutput{}
		out.Body.EnqueuedCount = count
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "pauseAdminJobTask",
		Method:      http.MethodPost,
		Path:        "/jobs/tasks/{task_id}/pause",
		Summary:     "Pause background task",
		Description: "Pauses processing of queued jobs for the specified task.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, input *AdminTaskPathInput) (*AdminTaskOutput, error) {
		if adminSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Admin job service unavailable")
		}
		task, err := adminSvc.PauseTask(ctx, input.TaskID)
		if err != nil {
			return nil, mapAdminJobError(err)
		}
		return &AdminTaskOutput{Body: toAdminJobTaskResponse(*task)}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "resumeAdminJobTask",
		Method:      http.MethodPost,
		Path:        "/jobs/tasks/{task_id}/resume",
		Summary:     "Resume background task",
		Description: "Resumes processing of queued jobs for the specified task.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, input *AdminTaskPathInput) (*AdminTaskOutput, error) {
		if adminSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Admin job service unavailable")
		}
		task, err := adminSvc.ResumeTask(ctx, input.TaskID)
		if err != nil {
			return nil, mapAdminJobError(err)
		}
		return &AdminTaskOutput{Body: toAdminJobTaskResponse(*task)}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "cancelWaitingAdminJobTask",
		Method:      http.MethodPost,
		Path:        "/jobs/tasks/{task_id}/cancel-waiting",
		Summary:     "Cancel waiting jobs for task",
		Description: "Cancels all waiting jobs belonging to the specified task.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, input *AdminTaskPathInput) (*CancelWaitingAdminTaskOutput, error) {
		if adminSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Admin job service unavailable")
		}
		count, err := adminSvc.CancelWaitingTask(ctx, input.TaskID)
		if err != nil {
			return nil, mapAdminJobError(err)
		}
		out := &CancelWaitingAdminTaskOutput{}
		out.Body.CancelledCount = count
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "retryFailedAdminJobTask",
		Method:      http.MethodPost,
		Path:        "/jobs/tasks/{task_id}/retry-failed",
		Summary:     "Retry all failed jobs for task",
		Description: "Re-queues all failed jobs belonging to the specified task.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, input *AdminTaskPathInput) (*RetryFailedAdminTaskOutput, error) {
		if adminSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Admin job service unavailable")
		}
		count, err := adminSvc.RetryFailedTask(ctx, input.TaskID)
		if err != nil {
			return nil, mapAdminJobError(err)
		}
		out := &RetryFailedAdminTaskOutput{}
		out.Body.RetriedCount = count
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "clearFailedAdminJobTask",
		Method:      http.MethodDelete,
		Path:        "/jobs/tasks/{task_id}/failed",
		Summary:     "Clear all failed jobs for task",
		Description: "Removes all failed jobs belonging to the specified task.",
		Tags:        []string{"Admin"},
	}, func(ctx context.Context, input *AdminTaskPathInput) (*ClearFailedAdminTaskOutput, error) {
		if adminSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Admin job service unavailable")
		}
		count, err := adminSvc.ClearFailedTask(ctx, input.TaskID)
		if err != nil {
			return nil, mapAdminJobError(err)
		}
		out := &ClearFailedAdminTaskOutput{}
		out.Body.DeletedCount = count
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "retryAdminFailedJob",
		Method:        http.MethodPost,
		Path:          "/jobs/failed/{id}/retry",
		Summary:       "Retry failed job",
		Description:   "Re-queues a specific failed job.",
		Tags:          []string{"Admin"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *AdminFailedJobIDInput) (*struct{}, error) {
		if adminSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Admin job service unavailable")
		}
		if err := adminSvc.RetryFailedJob(ctx, input.ID); err != nil {
			return nil, mapAdminJobError(err)
		}
		return nil, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "deleteAdminFailedJob",
		Method:        http.MethodDelete,
		Path:          "/jobs/failed/{id}",
		Summary:       "Delete failed job",
		Description:   "Removes a specific failed job record.",
		Tags:          []string{"Admin"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *AdminFailedJobIDInput) (*struct{}, error) {
		if adminSvc == nil {
			return nil, huma.Error503ServiceUnavailable("Admin job service unavailable")
		}
		if err := adminSvc.DeleteFailedJob(ctx, input.ID); err != nil {
			return nil, mapAdminJobError(err)
		}
		return nil, nil
	})
}

func toAdminJobTaskResponse(t jobs.TaskSummary) AdminJobTaskResponse {
	return AdminJobTaskResponse{
		ID:           t.ID,
		ActiveCount:  t.ActiveCount,
		WaitingCount: t.WaitingCount,
		FailedCount:  t.FailedCount,
		Paused:       t.Paused,
	}
}

func mapAdminJobError(err error) error {
	switch {
	case errors.Is(err, jobs.ErrUnknownTask):
		return huma.Error404NotFound("Task not found")
	case errors.Is(err, jobs.ErrJobNotFound):
		return huma.Error404NotFound("Job not found")
	case errors.Is(err, jobs.ErrJobRunning):
		return huma.Error409Conflict("Running jobs cannot be deleted")
	case errors.Is(err, jobs.ErrInvalidScope):
		return huma.Error422UnprocessableEntity(
			"Invalid run scope",
			&huma.ErrorDetail{Location: "body.scope", Message: "Must be 'missing' or 'all'"},
		)
	default:
		slog.Error("admin job operation failed", "error", err)
		return huma.Error500InternalServerError("Admin job operation failed")
	}
}
