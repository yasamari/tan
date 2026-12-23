package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/importer"
)

var (
	_ batchJobInserter           = (*JobEnqueuer)(nil)
	_ importer.ImportJobEnqueuer = (*JobEnqueuer)(nil)
)

// JobEnqueuer inserts River jobs using an insert-only client. It never runs workers.
type JobEnqueuer struct {
	client *river.Client[*sql.Tx]
}

// NewJobEnqueuer creates an insert-only River client backed by sqlDB.
func NewJobEnqueuer(sqlDB *sql.DB, logger *slog.Logger) (*JobEnqueuer, error) {
	if sqlDB == nil {
		return nil, errors.New("sql.DB must not be nil")
	}
	if logger == nil {
		logger = slog.Default()
	}
	client, err := river.NewClient(riverdatabasesql.New(sqlDB), &river.Config{
		Logger:               logger,
		SkipUnknownJobCheck:  true,
	})
	if err != nil {
		return nil, fmt.Errorf("create river enqueue client: %w", err)
	}
	return &JobEnqueuer{client: client}, nil
}

// EnqueueImageVariants enqueues a background job to generate image variants,
// automatically participating in an active database transaction from ctx when present.
func (e *JobEnqueuer) EnqueueImageVariants(ctx context.Context, imageID uuid.UUID) error {
	if err := e.insert(ctx, GenerateImageVariantsArgs{ImageID: imageID}); err != nil {
		return fmt.Errorf("enqueue image variants job: %w", err)
	}
	return nil
}

// EnqueueTagImage enqueues a background job to tag an image and extract its embedding,
// automatically participating in an active database transaction from ctx when present.
func (e *JobEnqueuer) EnqueueTagImage(ctx context.Context, imageID uuid.UUID) error {
	if err := e.insert(ctx, TagImageArgs{ImageID: imageID}); err != nil {
		return fmt.Errorf("enqueue tag image job: %w", err)
	}
	return nil
}

// EnqueueValidateImage enqueues a pre-stage validation/classification job,
// automatically participating in an active database transaction from ctx when present.
func (e *JobEnqueuer) EnqueueValidateImage(ctx context.Context, imageID uuid.UUID, enqueueTagging bool) error {
	if err := e.insert(ctx, ValidateImageArgs{ImageID: imageID, EnqueueTagging: enqueueTagging}); err != nil {
		return fmt.Errorf("enqueue validate image job: %w", err)
	}
	return nil
}

// EnqueueImportURL implements importer.ImportJobEnqueuer.
func (e *JobEnqueuer) EnqueueImportURL(ctx context.Context, req importer.EnqueueImportRequest) (int64, error) {
	args := ImportMediaArgs{
		RunID:           req.RunID,
		SourceID:        req.SourceID,
		Trigger:         req.Trigger,
		TargetURL:       req.TargetURL,
		SiteHint:        req.SiteHint,
		EnableRealCls:   req.EnableRealCls,
		AbortAfterSkips: req.AbortAfterSkips,
		MaxItems:        req.MaxItems,
		CookieProfile:   req.CookieProfile,
		Cursor:          req.Cursor,
		ForceReimport:   req.ForceReimport,
	}
	var (
		res *rivertype.JobInsertResult
		err error
	)
	if tx, ok := db.TxFromContext(ctx); ok {
		res, err = e.client.InsertTx(ctx, tx.Tx, args, nil)
	} else {
		res, err = e.client.Insert(ctx, args, nil)
	}
	if err != nil {
		return 0, fmt.Errorf("enqueue import media job: %w", err)
	}
	if res == nil || res.Job == nil {
		return 0, nil
	}
	return res.Job.ID, nil
}

// CancelImportJob implements importer.ImportJobEnqueuer via River's JobCancel API.
func (e *JobEnqueuer) CancelImportJob(ctx context.Context, jobID int64) error {
	if _, err := e.client.JobCancel(ctx, jobID); err != nil && !errors.Is(err, rivertype.ErrNotFound) {
		return fmt.Errorf("cancel import media job %d: %w", jobID, err)
	}
	return nil
}

func (e *JobEnqueuer) insert(ctx context.Context, args river.JobArgs) error {
	if tx, ok := db.TxFromContext(ctx); ok {
		_, err := e.client.InsertTx(ctx, tx.Tx, args, nil)
		return err
	}
	_, err := e.client.Insert(ctx, args, nil)
	return err
}

// InsertMany implements batchJobInserter.
func (e *JobEnqueuer) InsertMany(ctx context.Context, params []river.InsertManyParams) ([]*rivertype.JobInsertResult, error) {
	return e.client.InsertMany(ctx, params)
}
