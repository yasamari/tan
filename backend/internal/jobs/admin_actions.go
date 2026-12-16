package jobs

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/imaging"
)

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
	return m.processTaskJobs(ctx, taskID, []rivertype.JobState{
		rivertype.JobStateAvailable,
		rivertype.JobStatePending,
		rivertype.JobStateScheduled,
		rivertype.JobStateRetryable,
	}, "cancel", func(ctx context.Context, id int64) error {
		_, err := m.client.JobCancel(ctx, id)
		return err
	})
}

func (m *Manager) RetryFailedTask(ctx context.Context, taskID string) (int, error) {
	return m.processTaskJobs(ctx, taskID, []rivertype.JobState{
		rivertype.JobStateDiscarded,
	}, "retry", func(ctx context.Context, id int64) error {
		_, err := m.client.JobRetry(ctx, id)
		return err
	})
}

func (m *Manager) processTaskJobs(
	ctx context.Context,
	taskID string,
	states []rivertype.JobState,
	opName string,
	op func(ctx context.Context, jobID int64) error,
) (int, error) {
	def, ok := findTask(taskID)
	if !ok {
		return 0, ErrUnknownTask
	}

	seen := make(map[int64]struct{})
	var processed int
	for range 50 {
		res, err := m.client.JobList(
			ctx,
			river.NewJobListParams().
				First(100).
				Queues(def.queueName).
				States(states...),
		)
		if err != nil {
			return processed, fmt.Errorf("list %s jobs: %w", opName, err)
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
			if err := op(ctx, row.ID); err != nil && !errors.Is(err, rivertype.ErrNotFound) {
				return processed, fmt.Errorf("%s job %d: %w", opName, row.ID, err)
			}
			processed++
			progressed = true
		}
		if !progressed {
			break
		}
	}
	return processed, nil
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
