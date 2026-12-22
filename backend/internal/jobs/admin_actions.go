package jobs

import (
	"context"
	"errors"
	"fmt"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

func (m *AdminService) RunTask(ctx context.Context, taskID, scope string) (bool, error) {
	def, ok := findTask(taskID)
	if !ok {
		return false, ErrUnknownTask
	}
	if scope != RunScopeMissing && scope != RunScopeAll {
		return false, fmt.Errorf("%w: %q", ErrInvalidScope, scope)
	}

	switch taskID {
	case TaskImageVariants, TaskImageValidation, TaskImageTagging:
		res, err := m.client.Insert(
			ctx,
			BulkEnqueueTaskArgs{TaskID: taskID, Scope: scope},
			&river.InsertOpts{Queue: def.queueName},
		)
		if err != nil {
			return false, fmt.Errorf("enqueue bulk %s task: %w", taskID, err)
		}
		return !res.UniqueSkippedAsDuplicate, nil
	case TaskURLImport:
		return m.runURLImportTask(ctx, scope)
	case TaskVectorIndex:
		return m.runVectorIndexTask(ctx, scope)
	case TaskTagIndexSync:
		return m.runTagIndexSyncTask(ctx, scope)
	default:
		return false, ErrUnknownTask
	}
}

func (m *AdminService) runURLImportTask(ctx context.Context, scope string) (bool, error) {
	if m.importRepo == nil {
		return false, nil
	}
	sources, err := m.importRepo.ListSources(ctx)
	if err != nil {
		return false, fmt.Errorf("list import sources: %w", err)
	}
	queuedAny := false
	for _, src := range sources {
		if !src.Enabled {
			continue
		}
		sid := src.ID
		var abortPtr *int
		if scope == RunScopeAll {
			zero := 0
			abortPtr = &zero
		}
		res, err := m.client.Insert(ctx, ImportMediaArgs{
			SourceID:        &sid,
			Trigger:         "manual_source",
			AbortAfterSkips: abortPtr,
		}, nil)
		if err != nil {
			return queuedAny, fmt.Errorf("enqueue import source %s: %w", src.ID, err)
		}
		if !res.UniqueSkippedAsDuplicate {
			queuedAny = true
		}
	}
	return queuedAny, nil
}

func (m *AdminService) runVectorIndexTask(ctx context.Context, scope string) (bool, error) {
	force := scope == RunScopeAll
	res, err := m.client.Insert(ctx, MaintainVectorIndexArgs{Force: force}, nil)
	if err != nil {
		return false, fmt.Errorf("enqueue vector index maintenance job: %w", err)
	}
	return !res.UniqueSkippedAsDuplicate, nil
}

func (m *AdminService) runTagIndexSyncTask(ctx context.Context, scope string) (bool, error) {
	force := scope == RunScopeAll
	res, err := m.client.Insert(ctx, SyncTagIndexArgs{Force: force}, nil)
	if err != nil {
		return false, fmt.Errorf("enqueue tag index sync job: %w", err)
	}
	return !res.UniqueSkippedAsDuplicate, nil
}

func (m *AdminService) PauseTask(ctx context.Context, taskID string) (*TaskSummary, error) {
	def, ok := findTask(taskID)
	if !ok {
		return nil, ErrUnknownTask
	}

	if err := ensureRiverQueueRow(ctx, m.bunDB, def.queueName); err != nil {
		return nil, err
	}

	if err := m.client.QueuePause(ctx, def.queueName, nil); err != nil {
		return nil, fmt.Errorf("pause queue %s: %w", def.queueName, err)
	}
	return m.loadTaskSummary(ctx, taskID)
}

func (m *AdminService) ResumeTask(ctx context.Context, taskID string) (*TaskSummary, error) {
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

func (m *AdminService) CancelWaitingTask(ctx context.Context, taskID string) (int, error) {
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

func (m *AdminService) RetryFailedTask(ctx context.Context, taskID string) (int, error) {
	return m.processTaskJobs(ctx, taskID, []rivertype.JobState{
		rivertype.JobStateDiscarded,
	}, "retry", func(ctx context.Context, id int64) error {
		_, err := m.client.JobRetry(ctx, id)
		return err
	})
}

func (m *AdminService) processTaskJobs(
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

func (m *AdminService) ClearFailedTask(ctx context.Context, taskID string) (int, error) {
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

func (m *AdminService) RetryFailedJob(ctx context.Context, id int64) error {
	_, err := m.client.JobRetry(ctx, id)
	return mapRiverErr(err)
}

func (m *AdminService) DeleteFailedJob(ctx context.Context, id int64) error {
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
