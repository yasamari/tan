package api

import "time"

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
