package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/db"
)

func (m *AdminService) GetOverview(ctx context.Context) (*Overview, error) {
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
	parsedTargets := make(map[int64]string, len(listRes.Jobs))
	targetKinds := make(map[int64]string, len(listRes.Jobs))

	for _, row := range listRes.Jobs {
		if len(row.EncodedArgs) == 0 {
			continue
		}
		switch row.Kind {
		case KindGenerateImageVariants:
			targetKinds[row.ID] = FailedJobTargetKindImage
			var args GenerateImageVariantsArgs
			if err := json.Unmarshal(row.EncodedArgs, &args); err == nil && args.ImageID != uuid.Nil {
				parsedImageIDs[row.ID] = args.ImageID
				imageIDs = append(imageIDs, args.ImageID)
			}
		case KindValidateImage:
			targetKinds[row.ID] = FailedJobTargetKindImage
			var args ValidateImageArgs
			if err := json.Unmarshal(row.EncodedArgs, &args); err == nil && args.ImageID != uuid.Nil {
				parsedImageIDs[row.ID] = args.ImageID
				imageIDs = append(imageIDs, args.ImageID)
			}
		case KindTagImage:
			targetKinds[row.ID] = FailedJobTargetKindImage
			var args TagImageArgs
			if err := json.Unmarshal(row.EncodedArgs, &args); err == nil && args.ImageID != uuid.Nil {
				parsedImageIDs[row.ID] = args.ImageID
				imageIDs = append(imageIDs, args.ImageID)
			}
		case KindImportMedia:
			targetKinds[row.ID] = FailedJobTargetKindImport
			var args ImportMediaArgs
			if err := json.Unmarshal(row.EncodedArgs, &args); err == nil {
				if args.TargetURL != "" {
					parsedTargets[row.ID] = args.TargetURL
				} else if args.SourceID != nil {
					parsedTargets[row.ID] = args.SourceID.String()
				}
			}
		case KindBulkEnqueueTask:
			var args BulkEnqueueTaskArgs
			if err := json.Unmarshal(row.EncodedArgs, &args); err == nil {
				if args.Scope == RunScopeAll {
					targetKinds[row.ID] = FailedJobTargetKindBulkAll
				} else {
					targetKinds[row.ID] = FailedJobTargetKindBulkMissing
				}
			}
		case KindMaintainVectorIndex:
			var args MaintainVectorIndexArgs
			if err := json.Unmarshal(row.EncodedArgs, &args); err == nil {
				if args.Force {
					targetKinds[row.ID] = FailedJobTargetKindIndexForce
				} else {
					targetKinds[row.ID] = FailedJobTargetKindIndexCheck
				}
			}
		case KindSyncTagIndex:
			var args SyncTagIndexArgs
			if err := json.Unmarshal(row.EncodedArgs, &args); err == nil {
				if args.Force {
					targetKinds[row.ID] = FailedJobTargetKindTagIndexForce
				} else {
					targetKinds[row.ID] = FailedJobTargetKindTagIndexCheck
				}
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
		var target string
		if imgID, ok := parsedImageIDs[row.ID]; ok {
			if name, found := filenames[imgID]; found && name != "" {
				target = name
			} else {
				target = imgID.String()
			}
		} else if label, ok := parsedTargets[row.ID]; ok {
			target = label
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
			TargetKind:  targetKinds[row.ID],
			Error:       errMsg,
			Trace:       trace,
			FailedAt:    failedAt,
			Attempts:    row.Attempt,
			MaxAttempts: row.MaxAttempts,
		})
	}

	var vectorIndexStatus *db.VectorIndexStatus
	if m.vectorIndexRepo != nil {
		vectorIndexStatus, err = m.vectorIndexRepo.GetVectorIndexStatus(ctx)
		if err != nil {
			return nil, fmt.Errorf("load vector index status: %w", err)
		}
	}

	var tagIndexState *db.TagIndexSyncState
	if m.tagIndexRepo != nil {
		tagIndexState, err = m.tagIndexRepo.GetLatestSyncState(ctx)
		if err != nil {
			return nil, fmt.Errorf("load tag index sync state: %w", err)
		}
	}

	return &Overview{
		Tasks:       tasks,
		FailedJobs:  failedJobs,
		VectorIndex: vectorIndexStatus,
		TagIndex:    tagIndexState,
	}, nil
}

func (m *AdminService) loadTaskSummaries(ctx context.Context) ([]TaskSummary, error) {
	queueNames := make([]string, 0, len(registeredTasks))
	byQueue := make(map[string]*TaskSummary, len(registeredTasks))
	summaries := make([]TaskSummary, len(registeredTasks))
	for i, def := range registeredTasks {
		summaries[i] = TaskSummary{ID: def.id}
		byQueue[def.queueName] = &summaries[i]
		queueNames = append(queueNames, def.queueName)
	}

	counts, err := loadRiverJobCounts(ctx, m.bunDB, queueNames)
	if err != nil {
		return nil, err
	}

	for _, row := range counts {
		summary, ok := byQueue[row.QueueName]
		if !ok {
			continue
		}
		switch rivertype.JobState(row.State) {
		case rivertype.JobStateRunning:
			summary.ActiveCount += row.Count
		case rivertype.JobStateAvailable,
			rivertype.JobStatePending,
			rivertype.JobStateScheduled,
			rivertype.JobStateRetryable:
			summary.WaitingCount += row.Count
		case rivertype.JobStateDiscarded:
			summary.FailedCount += row.Count
		}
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

func (m *AdminService) loadTaskSummary(ctx context.Context, taskID string) (*TaskSummary, error) {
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
