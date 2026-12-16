package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/db"
)

type fakeVectorIndexRepo struct {
	calls []bool
	res   *db.VectorIndexMaintenanceResult
	err   error
}

func (f *fakeVectorIndexRepo) GetVectorIndexStatus(_ context.Context) (*db.VectorIndexStatus, error) {
	if f.res != nil {
		return f.res.Status, nil
	}
	return &db.VectorIndexStatus{}, nil
}

func (f *fakeVectorIndexRepo) MaintainVectorIndex(_ context.Context, force bool) (*db.VectorIndexMaintenanceResult, error) {
	f.calls = append(f.calls, force)
	if f.err != nil {
		return nil, f.err
	}
	return f.res, nil
}

func TestMaintainVectorIndexWorker_Work(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	repo := &fakeVectorIndexRepo{
		res: &db.VectorIndexMaintenanceResult{
			Rebuilt: true,
			Reason:  "manual_force",
			Status: &db.VectorIndexStatus{
				IndexName:       db.VectorIndexName,
				CurrentRowCount: 42,
				Lists:           []int{},
			},
		},
	}

	worker := NewMaintainVectorIndexWorker(repo, logger)
	require.NoError(t, worker.Work(ctx, &river.Job[MaintainVectorIndexArgs]{
		JobRow: &rivertype.JobRow{ID: 10},
		Args:   MaintainVectorIndexArgs{Force: false},
	}))
	require.NoError(t, worker.Work(ctx, &river.Job[MaintainVectorIndexArgs]{
		JobRow: &rivertype.JobRow{ID: 11},
		Args:   MaintainVectorIndexArgs{Force: true},
	}))
	assert.Equal(t, []bool{false, true}, repo.calls)

	repo.err = errors.New("lock timeout")
	err := worker.Work(ctx, &river.Job[MaintainVectorIndexArgs]{
		JobRow: &rivertype.JobRow{ID: 12},
		Args:   MaintainVectorIndexArgs{Force: false},
	})
	require.Error(t, err)
}
