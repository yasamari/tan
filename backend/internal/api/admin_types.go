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
	Target      string    `json:"target" doc:"Target label when applicable (e.g. original filename)"`
	TargetKind  string    `json:"target_kind,omitempty" doc:"Machine-readable target category (image, bulk_missing, bulk_all, index_check, index_force)"`
	Error       string    `json:"error" doc:"Latest error message"`
	Trace       string    `json:"trace,omitempty" doc:"Optional panic stack trace"`
	FailedAt    time.Time `json:"failed_at" doc:"Timestamp when the job failed"`
	Attempts    int       `json:"attempts" doc:"Attempts made"`
	MaxAttempts int       `json:"max_attempts" doc:"Maximum configured attempts"`
}

type AdminVectorIndexStatusResponse struct {
	Ready           bool      `json:"ready" doc:"Whether the search index is built and valid"`
	CurrentRowCount int64     `json:"current_row_count" doc:"Current number of analyzed images"`
	IndexedRowCount int64     `json:"indexed_row_count" doc:"Number of images when the index was last optimized"`
	LastRebuiltAt   time.Time `json:"last_rebuilt_at" doc:"Timestamp when the index was last optimized"`
	NeedsRebuild    bool      `json:"needs_rebuild" doc:"Whether optimization is recommended"`
}

type AdminTagIndexStatusResponse struct {
	BundleVersion int       `json:"bundle_version" doc:"Imported DBIX bundle format version"`
	BuiltDate     int       `json:"built_date" doc:"Upstream bundle build date (YYYYMMDD)"`
	TagCount      int       `json:"tag_count" doc:"Number of tags in the imported bundle"`
	SyncedAt      time.Time `json:"synced_at" doc:"Timestamp when the bundle was last imported"`
}

type AdminJobsOverviewOutput struct {
	Body struct {
		Tasks       []AdminJobTaskResponse          `json:"tasks"`
		FailedJobs  []AdminFailedJobResponse        `json:"failed_jobs"`
		VectorIndex *AdminVectorIndexStatusResponse `json:"vector_index,omitempty" doc:"Current search index status"`
		TagIndex    *AdminTagIndexStatusResponse    `json:"tag_index,omitempty" doc:"Current tag translation index sync status"`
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
		Queued bool `json:"queued" doc:"Whether a new background job was queued (false if an identical job is already active)"`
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
