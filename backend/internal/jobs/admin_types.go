package jobs

import (
	"context"
	"errors"
	"time"
)

const (
	TaskImageVariants = "image_variants"

	RunScopeMissing = "missing"
	RunScopeAll     = "all"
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
	kind      string
}

var registeredTasks = []taskDefinition{
	{
		id:        TaskImageVariants,
		queueName: QueueImageVariants,
		kind:      KindGenerateImageVariants,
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

// FailedJobItem represents a discarded background job with resolved human-friendly target details.
type FailedJobItem struct {
	ID          int64     `json:"id"`
	TaskID      string    `json:"task_id"`
	Target      string    `json:"target"`
	Error       string    `json:"error"`
	Trace       string    `json:"trace,omitempty"`
	FailedAt    time.Time `json:"failed_at"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"max_attempts"`
}

// Overview provides the task-centric administrative view of background processing.
type Overview struct {
	Tasks      []TaskSummary   `json:"tasks"`
	FailedJobs []FailedJobItem `json:"failed_jobs"`
}

// AdminService exposes task-centric administrative operations for background jobs.
type AdminService interface {
	GetOverview(ctx context.Context) (*Overview, error)
	RunTask(ctx context.Context, taskID, scope string) (int, error)
	PauseTask(ctx context.Context, taskID string) (*TaskSummary, error)
	ResumeTask(ctx context.Context, taskID string) (*TaskSummary, error)
	CancelWaitingTask(ctx context.Context, taskID string) (int, error)
	RetryFailedTask(ctx context.Context, taskID string) (int, error)
	ClearFailedTask(ctx context.Context, taskID string) (int, error)
	RetryFailedJob(ctx context.Context, id int64) error
	DeleteFailedJob(ctx context.Context, id int64) error
}

var _ AdminService = (*Manager)(nil)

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
