package jobs

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

type fakeBatchJobInserter struct {
	batches [][]river.InsertManyParams
}

func (f *fakeBatchJobInserter) InsertMany(_ context.Context, params []river.InsertManyParams) ([]*rivertype.JobInsertResult, error) {
	cp := append([]river.InsertManyParams(nil), params...)
	f.batches = append(f.batches, cp)
	results := make([]*rivertype.JobInsertResult, len(params))
	for i := range params {
		results[i] = &rivertype.JobInsertResult{}
	}
	return results, nil
}

func (f *fakeBatchJobInserter) collectedIDs() []uuid.UUID {
	var ids []uuid.UUID
	for _, batch := range f.batches {
		for _, p := range batch {
			switch v := p.Args.(type) {
			case GenerateImageVariantsArgs:
				ids = append(ids, v.ImageID)
			case TagImageArgs:
				ids = append(ids, v.ImageID)
			}
		}
	}
	return ids
}

func TestBulkEnqueueTaskWorker_VariantsMissingAndAll(t *testing.T) {
	ctx := context.Background()
	imgRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imgRepo)

	var allIDs []uuid.UUID
	for i := range 5 {
		id, err := uuid.NewV7()
		require.NoError(t, err)
		allIDs = append(allIDs, id)
		require.NoError(t, imgRepo.CreateImage(ctx, &db.Image{
			ID:               id,
			OriginalFilename: fmt.Sprintf("img-%d.png", i),
			StoragePath:      fmt.Sprintf("originals/%s.png", id),
			MimeType:         "image/png",
			CreatedAt:        time.Now().UTC(),
		}))
	}

	// First two images already have both variants and thumbhash; third has only thumbnail; fourth has both variants but no thumbhash; fifth has none.
	for _, id := range allIDs[:2] {
		require.NoError(t, imgRepo.UpdateImageThumbHash(ctx, id, "1QcSHQRnh493V4dIh4eXh1h4kJ"))
		for _, spec := range imaging.DefaultVariantSpecs() {
			require.NoError(t, imgRepo.UpsertImageVariant(ctx, &db.ImageVariant{
				ID:      uuid.New(),
				ImageID: id,
				Kind:    string(spec.Kind),
			}))
		}
	}
	require.NoError(t, imgRepo.UpsertImageVariant(ctx, &db.ImageVariant{
		ID:      uuid.New(),
		ImageID: allIDs[2],
		Kind:    db.VariantKindThumbnail,
	}))
	for _, spec := range imaging.DefaultVariantSpecs() {
		require.NoError(t, imgRepo.UpsertImageVariant(ctx, &db.ImageVariant{
			ID:      uuid.New(),
			ImageID: allIDs[3],
			Kind:    string(spec.Kind),
		}))
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Scope = missing across pageSize = 2
	inserterMissing := &fakeBatchJobInserter{}
	worker := NewBulkEnqueueTaskWorker(imgRepo, tagRepo, nil, logger)
	worker.inserter = inserterMissing
	worker.pageSize = 2

	require.NoError(t, worker.Work(ctx, &river.Job[BulkEnqueueTaskArgs]{
		JobRow: &rivertype.JobRow{ID: 1},
		Args:   BulkEnqueueTaskArgs{TaskID: TaskImageVariants, Scope: RunScopeMissing},
	}))
	assert.Len(t, inserterMissing.batches, 2, "3 missing items with pageSize 2 should span 2 batches")
	assert.ElementsMatch(t, allIDs[2:], inserterMissing.collectedIDs())

	// Scope = all across pageSize = 2
	inserterAll := &fakeBatchJobInserter{}
	worker.inserter = inserterAll

	require.NoError(t, worker.Work(ctx, &river.Job[BulkEnqueueTaskArgs]{
		JobRow: &rivertype.JobRow{ID: 2},
		Args:   BulkEnqueueTaskArgs{TaskID: TaskImageVariants, Scope: RunScopeAll},
	}))
	assert.Len(t, inserterAll.batches, 3, "5 total items with pageSize 2 should span 3 batches")
	assert.ElementsMatch(t, allIDs, inserterAll.collectedIDs())
}

func TestBulkEnqueueTaskWorker_TaggingMissingAndAll(t *testing.T) {
	ctx := context.Background()
	imgRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imgRepo)

	var allIDs []uuid.UUID
	for i := range 5 {
		id, err := uuid.NewV7()
		require.NoError(t, err)
		allIDs = append(allIDs, id)
		require.NoError(t, imgRepo.CreateImage(ctx, &db.Image{
			ID:               id,
			OriginalFilename: fmt.Sprintf("tag-%d.png", i),
			StoragePath:      fmt.Sprintf("originals/%s.png", id),
			MimeType:         "image/png",
			CreatedAt:        time.Now().UTC(),
		}))
	}

	// img[0]: no preview variant
	// img[1..4]: have preview variant
	for _, id := range allIDs[1:] {
		require.NoError(t, imgRepo.UpsertImageVariant(ctx, &db.ImageVariant{
			ID:      uuid.New(),
			ImageID: id,
			Kind:    db.VariantKindPreview,
		}))
	}
	// img[1]: already has an embedding
	require.NoError(t, tagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID:   allIDs[1],
		ModelID:   "test-model",
		Embedding: []float32{1, 0, 0},
	}))

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	worker := NewBulkEnqueueTaskWorker(imgRepo, tagRepo, nil, logger)
	worker.pageSize = 2

	inserterMissing := &fakeBatchJobInserter{}
	worker.inserter = inserterMissing
	require.NoError(t, worker.Work(ctx, &river.Job[BulkEnqueueTaskArgs]{
		JobRow: &rivertype.JobRow{ID: 3},
		Args:   BulkEnqueueTaskArgs{TaskID: TaskImageTagging, Scope: RunScopeMissing},
	}))
	assert.ElementsMatch(t, allIDs[2:], inserterMissing.collectedIDs())

	inserterAll := &fakeBatchJobInserter{}
	worker.inserter = inserterAll
	require.NoError(t, worker.Work(ctx, &river.Job[BulkEnqueueTaskArgs]{
		JobRow: &rivertype.JobRow{ID: 4},
		Args:   BulkEnqueueTaskArgs{TaskID: TaskImageTagging, Scope: RunScopeAll},
	}))
	assert.ElementsMatch(t, allIDs[1:], inserterAll.collectedIDs())
}

func TestBulkEnqueueTaskWorker_CancelsInvalidArgs(t *testing.T) {
	ctx := context.Background()
	imgRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imgRepo)
	worker := NewBulkEnqueueTaskWorker(imgRepo, tagRepo, nil, nil)
	worker.inserter = &fakeBatchJobInserter{}

	var cancelErr *rivertype.JobCancelError

	err := worker.Work(ctx, &river.Job[BulkEnqueueTaskArgs]{
		JobRow: &rivertype.JobRow{ID: 5},
		Args:   BulkEnqueueTaskArgs{TaskID: "unknown_task", Scope: RunScopeMissing},
	})
	require.ErrorAs(t, err, &cancelErr)

	err = worker.Work(ctx, &river.Job[BulkEnqueueTaskArgs]{
		JobRow: &rivertype.JobRow{ID: 6},
		Args:   BulkEnqueueTaskArgs{TaskID: TaskImageVariants, Scope: "invalid"},
	})
	require.ErrorAs(t, err, &cancelErr)
}

func TestBulkEnqueueAndAdminOverview_PostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TAN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TAN_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	cfg := config.Config{
		DB: config.DBConfig{URL: dsn},
		Worker: config.WorkerConfig{
			EnableImageVariantWorker: true,
			ImageVariantConcurrency:  1,
		},
	}

	handle, err := db.Open(ctx, cfg)
	require.NoError(t, err)
	defer func() { _ = handle.Close() }()

	_, err = db.Migrate(ctx, handle.Bun)
	require.NoError(t, err)
	_, err = Migrate(ctx, handle.Pool)
	require.NoError(t, err)

	imgRepo := db.NewImageRepository(handle.Bun)
	tagRepo := db.NewTagRepository(handle.Bun)
	vecRepo := db.NewVectorIndexRepository(handle.Bun)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	processor := imaging.NewVipsProcessor(logger)

	var testImgIDs []uuid.UUID
	for i := range 2 {
		imgID, err := uuid.NewV7()
		require.NoError(t, err)
		pngData := testutil.EncodePNG(t, 200+i, 100)
		stored := testutil.StoreOriginal(t, store, imgID, pngData)
		require.NoError(t, imgRepo.CreateImage(ctx, &db.Image{
			ID:               imgID,
			OriginalFilename: fmt.Sprintf("bulk-%d.png", i),
			StoragePath:      stored.StoragePath,
			MimeType:         stored.MimeType,
			SizeBytes:        stored.SizeBytes,
			SHA256:           stored.SHA256,
			Width:            &stored.Width,
			Height:           &stored.Height,
			CreatedAt:        time.Now().UTC(),
		}))
		testImgIDs = append(testImgIDs, imgID)
	}

	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanCancel()
		for _, id := range testImgIDs {
			_ = imgRepo.DeleteImage(cleanCtx, id)
		}
		_, _ = handle.Pool.Exec(cleanCtx, `DELETE FROM river_job WHERE kind IN ($1, $2, $3, $4)`, KindBulkEnqueueTask, KindGenerateImageVariants, KindTagImage, KindMaintainVectorIndex)
	})

	enqueuer, err := NewJobEnqueuer(handle.SQL, logger)
	require.NoError(t, err)

	variantWorker := NewGenerateImageVariantsWorker(imgRepo, store, processor, tagRepo, enqueuer, logger)
	bulkWorker := NewBulkEnqueueTaskWorker(imgRepo, tagRepo, enqueuer, logger)
	bulkWorker.pageSize = 1

	admin := NewAdminService(enqueuer, handle, imgRepo, vecRepo, nil, logger)

	queued, err := admin.RunTask(ctx, TaskImageVariants, RunScopeMissing)
	require.NoError(t, err)
	assert.True(t, queued)

	// Immediately calling RunTask again with same task & scope must deduplicate via River UniqueOpts.
	queuedAgain, err := admin.RunTask(ctx, TaskImageVariants, RunScopeMissing)
	require.NoError(t, err)
	assert.False(t, queuedAgain)

	runtime, err := NewJobRuntime(cfg.Worker, handle.SQL, handle.Pool, variantWorker, nil, nil, nil, nil, nil, nil, bulkWorker, nil, nil, logger)
	require.NoError(t, err)
	require.NoError(t, runtime.Start(ctx))
	defer func() { _ = runtime.Stop(context.Background()) }()

	require.Eventually(t, func() bool {
		for _, id := range testImgIDs {
			variants, err := imgRepo.ListImageVariants(ctx, id)
			if err != nil || len(variants) < 2 {
				return false
			}
			img, err := imgRepo.GetImageByID(ctx, id)
			if err != nil || img.ThumbHash == nil || *img.ThumbHash == "" {
				return false
			}
		}
		return true
	}, 20*time.Second, 100*time.Millisecond)

	// Verify failed job target_kind mapping without Japanese strings.
	bulkRes, err := enqueuer.client.Insert(ctx, BulkEnqueueTaskArgs{TaskID: TaskImageTagging, Scope: RunScopeAll}, &river.InsertOpts{
		Queue: QueueImageTagging,
	})
	require.NoError(t, err)
	vecRes, err := enqueuer.client.Insert(ctx, MaintainVectorIndexArgs{Force: true}, nil)
	require.NoError(t, err)

	_, err = handle.Pool.Exec(ctx, `
		UPDATE river_job
		SET state = 'discarded', finalized_at = NOW(), errors = ARRAY['{"error":"boom","attempt":1,"at":"2026-12-16T00:00:00Z"}'::jsonb]
		WHERE id = ANY($1)
	`, []int64{bulkRes.Job.ID, vecRes.Job.ID})
	require.NoError(t, err)

	overview, err := admin.GetOverview(ctx)
	require.NoError(t, err)

	byJobID := make(map[int64]FailedJobItem, len(overview.FailedJobs))
	for _, fj := range overview.FailedJobs {
		byJobID[fj.ID] = fj
	}

	bulkItem, ok := byJobID[bulkRes.Job.ID]
	require.True(t, ok)
	assert.Equal(t, TaskImageTagging, bulkItem.TaskID)
	assert.Empty(t, bulkItem.Target)
	assert.Equal(t, FailedJobTargetKindBulkAll, bulkItem.TargetKind)

	vecItem, ok := byJobID[vecRes.Job.ID]
	require.True(t, ok)
	assert.Equal(t, TaskVectorIndex, vecItem.TaskID)
	assert.Empty(t, vecItem.Target)
	assert.Equal(t, FailedJobTargetKindIndexForce, vecItem.TargetKind)

	// Verify context-propagated transaction with insert-only River client (rollback & commit).
	txManager := db.NewTransactor(handle.Bun)
	rollbackID, err := uuid.NewV7()
	require.NoError(t, err)
	rollbackErr := txManager.RunInTx(ctx, func(txCtx context.Context) error {
		if err := imgRepo.CreateImage(txCtx, &db.Image{
			ID:               rollbackID,
			OriginalFilename: "rollback.png",
			StoragePath:      "originals/rollback.png",
			MimeType:         "image/png",
			SizeBytes:        100,
			SHA256:           rollbackID.String(),
			CreatedAt:        time.Now().UTC(),
		}); err != nil {
			return err
		}
		if err := enqueuer.EnqueueImageVariants(txCtx, rollbackID); err != nil {
			return err
		}
		return fmt.Errorf("force rollback")
	})
	require.Error(t, rollbackErr)
	_, err = imgRepo.GetImageByID(ctx, rollbackID)
	require.ErrorIs(t, err, db.ErrNotFound)

	var rollbackJobCount int
	require.NoError(t, handle.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM river_job WHERE args->>'image_id' = $1`, rollbackID.String()).Scan(&rollbackJobCount))
	assert.Equal(t, 0, rollbackJobCount)

	commitID, err := uuid.NewV7()
	require.NoError(t, err)
	require.NoError(t, txManager.RunInTx(ctx, func(txCtx context.Context) error {
		if err := imgRepo.CreateImage(txCtx, &db.Image{
			ID:               commitID,
			OriginalFilename: "commit.png",
			StoragePath:      "originals/commit.png",
			MimeType:         "image/png",
			SizeBytes:        100,
			SHA256:           commitID.String(),
			CreatedAt:        time.Now().UTC(),
		}); err != nil {
			return err
		}
		return enqueuer.EnqueueImageVariants(txCtx, commitID)
	}))
	committedImg, err := imgRepo.GetImageByID(ctx, commitID)
	require.NoError(t, err)
	assert.Equal(t, "commit.png", committedImg.OriginalFilename)

	var commitJobCount int
	require.NoError(t, handle.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM river_job WHERE args->>'image_id' = $1`, commitID.String()).Scan(&commitJobCount))
	assert.Equal(t, 1, commitJobCount)

	// Verify RecoverStaleRuns unlocks a source whose running import_run points to a non-existent River job.
	importRepo := db.NewImportRepository(handle.Bun)
	src, err := importRepo.CreateSource(ctx, &db.ImportSource{
		Name:            "Stale Run Recovery Test",
		Site:            "generic",
		URL:             "https://example.com/stale-recovery",
		Enabled:         true,
		IntervalMinutes: 60,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanCancel()
		_ = importRepo.DeleteSource(cleanCtx, src.ID)
	})
	orphanJobID := int64(999999999)
	staleRun, err := importRepo.CreateRun(ctx, &db.ImportRun{
		SourceID:   &src.ID,
		Trigger:    db.ImportTriggerPeriodic,
		TargetURL:  src.URL,
		Status:     db.ImportStatusRunning,
		RiverJobID: &orphanJobID,
	})
	require.NoError(t, err)
	recovered, err := importRepo.RecoverStaleRuns(ctx)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, recovered, int64(1))
	refreshed, err := importRepo.GetRunByID(ctx, staleRun.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ImportStatusFailed, refreshed.Status)
	assert.NotNil(t, refreshed.FinishedAt)
	newRun, err := importRepo.CreateRun(ctx, &db.ImportRun{
		SourceID:  &src.ID,
		Trigger:   db.ImportTriggerManualSource,
		TargetURL: src.URL,
		Status:    db.ImportStatusQueued,
	})
	require.NoError(t, err)
	newRun.Status = db.ImportStatusCompleted
	require.NoError(t, importRepo.UpdateRun(ctx, newRun))
}
