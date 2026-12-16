package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/imaging"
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

func (m *Manager) GetOverview(ctx context.Context) (*Overview, error) {
	tasks, err := m.loadTaskSummaries(ctx)
	if err != nil {
		return nil, err
	}

	listRes, err := m.client.JobList(
		ctx,
		river.NewJobListParams().
			First(50).
			States(rivertype.JobStateDiscarded).
			OrderBy(river.JobListOrderByFinalizedAt, river.SortOrderDesc),
	)
	if err != nil {
		return nil, fmt.Errorf("list failed river jobs: %w", err)
	}

	imageIDs := make([]uuid.UUID, 0, len(listRes.Jobs))
	parsedImageIDs := make(map[int64]uuid.UUID, len(listRes.Jobs))
	for _, row := range listRes.Jobs {
		if row.Kind == KindGenerateImageVariants && len(row.EncodedArgs) > 0 {
			var args GenerateImageVariantsArgs
			if err := json.Unmarshal(row.EncodedArgs, &args); err == nil && args.ImageID != uuid.Nil {
				parsedImageIDs[row.ID] = args.ImageID
				imageIDs = append(imageIDs, args.ImageID)
			}
		}
	}

	filenames := map[uuid.UUID]string{}
	if m.imageRepo != nil && len(imageIDs) > 0 {
		filenames, err = m.imageRepo.GetImageFilenamesByIDs(ctx, imageIDs)
		if err != nil {
			return nil, fmt.Errorf("resolve failed job filenames: %w", err)
		}
	}

	failedJobs := make([]FailedJobItem, 0, len(listRes.Jobs))
	for _, row := range listRes.Jobs {
		target := ""
		if imgID, ok := parsedImageIDs[row.ID]; ok {
			if name, found := filenames[imgID]; found && name != "" {
				target = name
			} else {
				target = imgID.String()
			}
		}

		var errMsg, trace string
		if len(row.Errors) > 0 {
			lastErr := row.Errors[len(row.Errors)-1]
			errMsg = lastErr.Error
			trace = lastErr.Trace
		}

		failedAt := row.CreatedAt
		if row.FinalizedAt != nil {
			failedAt = *row.FinalizedAt
		}

		failedJobs = append(failedJobs, FailedJobItem{
			ID:          row.ID,
			TaskID:      taskIDForQueue(row.Queue),
			Target:      target,
			Error:       errMsg,
			Trace:       trace,
			FailedAt:    failedAt,
			Attempts:    row.Attempt,
			MaxAttempts: row.MaxAttempts,
		})
	}

	return &Overview{
		Tasks:      tasks,
		FailedJobs: failedJobs,
	}, nil
}

func (m *Manager) loadTaskSummaries(ctx context.Context) ([]TaskSummary, error) {
	queueNames := make([]string, 0, len(registeredTasks))
	byQueue := make(map[string]*TaskSummary, len(registeredTasks))
	summaries := make([]TaskSummary, len(registeredTasks))
	for i, def := range registeredTasks {
		summaries[i] = TaskSummary{ID: def.id}
		byQueue[def.queueName] = &summaries[i]
		queueNames = append(queueNames, def.queueName)
	}

	rows, err := m.pool.Query(ctx, `
		SELECT queue, state::text, COUNT(*)
		FROM river_job
		WHERE queue = ANY($1)
		GROUP BY queue, state
	`, queueNames)
	if err != nil {
		return nil, fmt.Errorf("count river jobs by task: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			queueName string
			state     string
			cnt       int64
		)
		if err := rows.Scan(&queueName, &state, &cnt); err != nil {
			return nil, fmt.Errorf("scan task counts: %w", err)
		}
		summary, ok := byQueue[queueName]
		if !ok {
			continue
		}
		switch rivertype.JobState(state) {
		case rivertype.JobStateRunning:
			summary.ActiveCount += cnt
		case rivertype.JobStateAvailable,
			rivertype.JobStatePending,
			rivertype.JobStateScheduled,
			rivertype.JobStateRetryable:
			summary.WaitingCount += cnt
		case rivertype.JobStateDiscarded:
			summary.FailedCount += cnt
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate task counts: %w", err)
	}

	queueRes, err := m.client.QueueList(ctx, river.NewQueueListParams().First(100))
	if err != nil {
		return nil, fmt.Errorf("list river queues: %w", err)
	}
	for _, q := range queueRes.Queues {
		if summary, ok := byQueue[q.Name]; ok {
			summary.Paused = q.PausedAt != nil
		}
	}

	return summaries, nil
}

func (m *Manager) loadTaskSummary(ctx context.Context, taskID string) (*TaskSummary, error) {
	summaries, err := m.loadTaskSummaries(ctx)
	if err != nil {
		return nil, err
	}
	for i := range summaries {
		if summaries[i].ID == taskID {
			return &summaries[i], nil
		}
	}
	return nil, ErrUnknownTask
}

func (m *Manager) RunTask(ctx context.Context, taskID, scope string) (int, error) {
	if _, ok := findTask(taskID); !ok {
		return 0, ErrUnknownTask
	}
	if m.imageRepo == nil {
		return 0, errors.New("image repository is unavailable")
	}

	switch scope {
	case RunScopeMissing:
		specs := imaging.DefaultVariantSpecs()
		kinds := make([]string, 0, len(specs))
		for _, spec := range specs {
			kinds = append(kinds, spec.Kind)
		}
		missingIDs, err := m.imageRepo.ListImageIDsMissingVariants(ctx, kinds, 5000)
		if err != nil {
			return 0, fmt.Errorf("query images missing variants: %w", err)
		}
		return m.enqueueVariantChunks(ctx, missingIDs)

	case RunScopeAll:
		var (
			total   int
			afterID *uuid.UUID
		)
		const pageSize = 500
		for {
			ids, err := m.imageRepo.ListAllImageIDs(ctx, afterID, pageSize)
			if err != nil {
				return total, fmt.Errorf("list all image ids: %w", err)
			}
			if len(ids) == 0 {
				break
			}
			inserted, err := m.enqueueVariantChunks(ctx, ids)
			if err != nil {
				return total, err
			}
			total += inserted
			if len(ids) < pageSize {
				break
			}
			last := ids[len(ids)-1]
			afterID = &last
		}
		return total, nil

	default:
		return 0, fmt.Errorf("%w: %q", ErrInvalidScope, scope)
	}
}

func (m *Manager) enqueueVariantChunks(ctx context.Context, imageIDs []uuid.UUID) (int, error) {
	if len(imageIDs) == 0 {
		return 0, nil
	}

	const chunkSize = 500
	var enqueued int
	for start := 0; start < len(imageIDs); start += chunkSize {
		end := min(start+chunkSize, len(imageIDs))
		batch := make([]river.InsertManyParams, 0, end-start)
		for _, id := range imageIDs[start:end] {
			batch = append(batch, river.InsertManyParams{
				Args: GenerateImageVariantsArgs{ImageID: id},
			})
		}
		results, err := m.client.InsertMany(ctx, batch)
		if err != nil {
			return enqueued, fmt.Errorf("enqueue variant batch: %w", err)
		}
		for _, res := range results {
			if !res.UniqueSkippedAsDuplicate {
				enqueued++
			}
		}
	}
	return enqueued, nil
}

func (m *Manager) PauseTask(ctx context.Context, taskID string) (*TaskSummary, error) {
	def, ok := findTask(taskID)
	if !ok {
		return nil, ErrUnknownTask
	}

	// Ensure queue row exists so pausing succeeds even before any worker process starts.
	if _, err := m.pool.Exec(ctx, `
		INSERT INTO river_queue (name, created_at, metadata, paused_at, updated_at)
		VALUES ($1, NOW(), '{}'::jsonb, NULL, NOW())
		ON CONFLICT (name) DO NOTHING
	`, def.queueName); err != nil {
		return nil, fmt.Errorf("ensure river queue row: %w", err)
	}

	if err := m.client.QueuePause(ctx, def.queueName, nil); err != nil {
		return nil, fmt.Errorf("pause queue %s: %w", def.queueName, err)
	}
	return m.loadTaskSummary(ctx, taskID)
}

func (m *Manager) ResumeTask(ctx context.Context, taskID string) (*TaskSummary, error) {
	def, ok := findTask(taskID)
	if !ok {
		return nil, ErrUnknownTask
	}

	if _, err := m.client.QueueGet(ctx, def.queueName); err != nil {
		if errors.Is(err, rivertype.ErrNotFound) {
			return m.loadTaskSummary(ctx, taskID)
		}
		return nil, fmt.Errorf("get queue %s: %w", def.queueName, err)
	}

	if err := m.client.QueueResume(ctx, def.queueName, nil); err != nil {
		return nil, fmt.Errorf("resume queue %s: %w", def.queueName, err)
	}
	return m.loadTaskSummary(ctx, taskID)
}

func (m *Manager) CancelWaitingTask(ctx context.Context, taskID string) (int, error) {
	def, ok := findTask(taskID)
	if !ok {
		return 0, ErrUnknownTask
	}

	seen := make(map[int64]struct{})
	var cancelled int
	for range 50 {
		res, err := m.client.JobList(
			ctx,
			river.NewJobListParams().
				First(100).
				Queues(def.queueName).
				States(
					rivertype.JobStateAvailable,
					rivertype.JobStatePending,
					rivertype.JobStateScheduled,
					rivertype.JobStateRetryable,
				),
		)
		if err != nil {
			return cancelled, fmt.Errorf("list waiting jobs: %w", err)
		}
		if len(res.Jobs) == 0 {
			break
		}

		progressed := false
		for _, row := range res.Jobs {
			if _, dup := seen[row.ID]; dup {
				continue
			}
			seen[row.ID] = struct{}{}
			if _, err := m.client.JobCancel(ctx, row.ID); err != nil && !errors.Is(err, rivertype.ErrNotFound) {
				return cancelled, fmt.Errorf("cancel job %d: %w", row.ID, err)
			}
			cancelled++
			progressed = true
		}
		if !progressed {
			break
		}
	}
	return cancelled, nil
}

func (m *Manager) RetryFailedTask(ctx context.Context, taskID string) (int, error) {
	def, ok := findTask(taskID)
	if !ok {
		return 0, ErrUnknownTask
	}

	seen := make(map[int64]struct{})
	var retried int
	for range 50 {
		res, err := m.client.JobList(
			ctx,
			river.NewJobListParams().
				First(100).
				Queues(def.queueName).
				States(rivertype.JobStateDiscarded),
		)
		if err != nil {
			return retried, fmt.Errorf("list failed jobs: %w", err)
		}
		if len(res.Jobs) == 0 {
			break
		}

		progressed := false
		for _, row := range res.Jobs {
			if _, dup := seen[row.ID]; dup {
				continue
			}
			seen[row.ID] = struct{}{}
			if _, err := m.client.JobRetry(ctx, row.ID); err != nil && !errors.Is(err, rivertype.ErrNotFound) {
				return retried, fmt.Errorf("retry job %d: %w", row.ID, err)
			}
			retried++
			progressed = true
		}
		if !progressed {
			break
		}
	}
	return retried, nil
}

func (m *Manager) ClearFailedTask(ctx context.Context, taskID string) (int, error) {
	def, ok := findTask(taskID)
	if !ok {
		return 0, ErrUnknownTask
	}

	var deleted int
	for range 50 {
		res, err := m.client.JobDeleteMany(
			ctx,
			river.NewJobDeleteManyParams().
				First(500).
				Queues(def.queueName).
				States(rivertype.JobStateDiscarded),
		)
		if err != nil {
			return deleted, fmt.Errorf("clear failed jobs: %w", err)
		}
		if len(res.Jobs) == 0 {
			break
		}
		deleted += len(res.Jobs)
	}
	return deleted, nil
}

func (m *Manager) RetryFailedJob(ctx context.Context, id int64) error {
	_, err := m.client.JobRetry(ctx, id)
	return mapRiverErr(err)
}

func (m *Manager) DeleteFailedJob(ctx context.Context, id int64) error {
	_, err := m.client.JobDelete(ctx, id)
	return mapRiverErr(err)
}

func mapRiverErr(err error) error {
	switch {
	case errors.Is(err, rivertype.ErrNotFound):
		return ErrJobNotFound
	case errors.Is(err, rivertype.ErrJobRunning):
		return ErrJobRunning
	default:
		return err
	}
}
