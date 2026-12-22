package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/yasamari/tan/backend/internal/db"
)

const (
	TaskImageVariants   = "image_variants"
	TaskImageValidation = "image_validation"
	TaskImageTagging    = "image_tagging"
	TaskURLImport       = "url_import"
	TaskVectorIndex     = "vector_index_maintenance"
	TaskTagIndexSync    = "tag_index_sync"

	RunScopeMissing = "missing"
	RunScopeAll     = "all"

	FailedJobTargetKindImage         = "image"
	FailedJobTargetKindImport        = "import"
	FailedJobTargetKindBulkMissing   = "bulk_missing"
	FailedJobTargetKindBulkAll       = "bulk_all"
	FailedJobTargetKindIndexCheck    = "index_check"
	FailedJobTargetKindIndexForce    = "index_force"
	FailedJobTargetKindTagIndexCheck = "tag_index_check"
	FailedJobTargetKindTagIndexForce = "tag_index_force"
)

var (
	ErrUnknownTask  = errors.New("unknown job task")
	ErrInvalidScope = errors.New("invalid run scope")
	ErrJobNotFound  = errors.New("job not found")
	ErrJobRunning   = errors.New("running jobs cannot be deleted")
)

type taskDefinition struct {
	id        string
	queueName string
}

var registeredTasks = []taskDefinition{
	{
		id:        TaskImageVariants,
		queueName: QueueImageVariants,
	},
	{
		id:        TaskImageValidation,
		queueName: QueueImageValidation,
	},
	{
		id:        TaskImageTagging,
		queueName: QueueImageTagging,
	},
	{
		id:        TaskURLImport,
		queueName: QueueURLImport,
	},
	{
		id:        TaskVectorIndex,
		queueName: QueueVectorIndex,
	},
	{
		id:        TaskTagIndexSync,
		queueName: QueueTagIndex,
	},
}

// TaskSummary represents aggregated status for a domain background task.
type TaskSummary struct {
	ID           string `json:"id"`
	ActiveCount  int64  `json:"active_count"`
	WaitingCount int64  `json:"waiting_count"`
	FailedCount  int64  `json:"failed_count"`
	Paused       bool   `json:"paused"`
}

// FailedJobItem represents a discarded background job with resolved target metadata.
type FailedJobItem struct {
	ID          int64     `json:"id"`
	TaskID      string    `json:"task_id"`
	Target      string    `json:"target"`
	TargetKind  string    `json:"target_kind,omitempty"`
	Error       string    `json:"error"`
	Trace       string    `json:"trace,omitempty"`
	FailedAt    time.Time `json:"failed_at"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"max_attempts"`
}

// Overview provides the task-centric administrative view of background processing.
type Overview struct {
	Tasks       []TaskSummary         `json:"tasks"`
	FailedJobs  []FailedJobItem       `json:"failed_jobs"`
	VectorIndex *db.VectorIndexStatus `json:"vector_index,omitempty"`
	TagIndex    *db.TagIndexSyncState `json:"tag_index,omitempty"`
}

// AdminService exposes task-centric administrative operations for background jobs.
type AdminJobService interface {
	GetOverview(ctx context.Context) (*Overview, error)
	RunTask(ctx context.Context, taskID, scope string) (bool, error)
	PauseTask(ctx context.Context, taskID string) (*TaskSummary, error)
	ResumeTask(ctx context.Context, taskID string) (*TaskSummary, error)
	CancelWaitingTask(ctx context.Context, taskID string) (int, error)
	RetryFailedTask(ctx context.Context, taskID string) (int, error)
	ClearFailedTask(ctx context.Context, taskID string) (int, error)
	RetryFailedJob(ctx context.Context, id int64) error
	DeleteFailedJob(ctx context.Context, id int64) error
}

var _ AdminJobService = (*AdminService)(nil)

func findTask(taskID string) (taskDefinition, bool) {
	for _, t := range registeredTasks {
		if t.id == taskID {
			return t, true
		}
	}
	return taskDefinition{}, false
}

func taskIDForQueue(queueName string) string {
	for _, t := range registeredTasks {
		if t.queueName == queueName {
			return t.id
		}
	}
	return queueName
}
