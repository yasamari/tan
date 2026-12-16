package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/samber/do/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/jobs"
)

type fakeAdminJobService struct {
	mu          sync.Mutex
	tasks       map[string]jobs.TaskSummary
	order       []string
	failed      map[int64]jobs.FailedJobItem
	vectorIndex *db.VectorIndexStatus
}

func newFakeAdminJobService() *fakeAdminJobService {
	now := time.Now().UTC()
	order := []string{
		jobs.TaskImageVariants,
		jobs.TaskImageTagging,
		jobs.TaskVectorIndex,
	}
	tasks := map[string]jobs.TaskSummary{
		jobs.TaskImageVariants: {
			ID:           jobs.TaskImageVariants,
			ActiveCount:  0,
			WaitingCount: 2,
			FailedCount:  1,
			Paused:       false,
		},
		jobs.TaskImageTagging: {
			ID:           jobs.TaskImageTagging,
			ActiveCount:  1,
			WaitingCount: 0,
			FailedCount:  0,
			Paused:       false,
		},
		jobs.TaskVectorIndex: {
			ID:           jobs.TaskVectorIndex,
			ActiveCount:  0,
			WaitingCount: 0,
			FailedCount:  0,
			Paused:       false,
		},
	}
	return &fakeAdminJobService{
		tasks: tasks,
		order: order,
		failed: map[int64]jobs.FailedJobItem{
			10: {
				ID:          10,
				TaskID:      jobs.TaskImageVariants,
				Target:      "broken.png",
				TargetKind:  jobs.FailedJobTargetKindImage,
				Error:       "decode error",
				FailedAt:    now,
				Attempts:    5,
				MaxAttempts: 5,
			},
			11: {
				ID:          11,
				TaskID:      jobs.TaskImageVariants,
				Target:      "running.png",
				TargetKind:  jobs.FailedJobTargetKindImage,
				Error:       "in progress",
				FailedAt:    now,
				Attempts:    1,
				MaxAttempts: 5,
			},
			12: {
				ID:          12,
				TaskID:      jobs.TaskVectorIndex,
				Target:      "",
				TargetKind:  jobs.FailedJobTargetKindIndexForce,
				Error:       "lock timeout",
				FailedAt:    now,
				Attempts:    3,
				MaxAttempts: 3,
			},
		},
		vectorIndex: &db.VectorIndexStatus{
			IndexName:       db.VectorIndexName,
			IndexExists:     true,
			IndexValid:      true,
			CurrentRowCount: 42,
			IndexedRowCount: 42,
			Lists:           []int{},
			Probes:          "",
			LastRebuiltAt:   now,
			NeedsRebuild:    false,
			RebuildReason:   "up_to_date",
			DesiredLists:    []int{},
			DesiredProbes:   "",
		},
	}
}

func (f *fakeAdminJobService) GetOverview(_ context.Context) (*jobs.Overview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	taskList := make([]jobs.TaskSummary, 0, len(f.order))
	for _, id := range f.order {
		taskList = append(taskList, f.tasks[id])
	}
	list := make([]jobs.FailedJobItem, 0, len(f.failed))
	for _, item := range f.failed {
		list = append(list, item)
	}
	return &jobs.Overview{
		Tasks:       taskList,
		FailedJobs:  list,
		VectorIndex: f.vectorIndex,
	}, nil
}

func (f *fakeAdminJobService) RunTask(_ context.Context, taskID, scope string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[taskID]
	if !ok {
		return false, jobs.ErrUnknownTask
	}
	if scope != jobs.RunScopeMissing && scope != jobs.RunScopeAll {
		return false, jobs.ErrInvalidScope
	}
	task.WaitingCount++
	f.tasks[taskID] = task
	return true, nil
}

func (f *fakeAdminJobService) PauseTask(_ context.Context, taskID string) (*jobs.TaskSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[taskID]
	if !ok {
		return nil, jobs.ErrUnknownTask
	}
	task.Paused = true
	f.tasks[taskID] = task
	cp := task
	return &cp, nil
}

func (f *fakeAdminJobService) ResumeTask(_ context.Context, taskID string) (*jobs.TaskSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[taskID]
	if !ok {
		return nil, jobs.ErrUnknownTask
	}
	task.Paused = false
	f.tasks[taskID] = task
	cp := task
	return &cp, nil
}

func (f *fakeAdminJobService) CancelWaitingTask(_ context.Context, taskID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[taskID]
	if !ok {
		return 0, jobs.ErrUnknownTask
	}
	n := int(task.WaitingCount)
	task.WaitingCount = 0
	f.tasks[taskID] = task
	return n, nil
}

func (f *fakeAdminJobService) RetryFailedTask(_ context.Context, taskID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[taskID]
	if !ok {
		return 0, jobs.ErrUnknownTask
	}
	n := 0
	for id, item := range f.failed {
		if item.TaskID == taskID {
			delete(f.failed, id)
			n++
		}
	}
	task.FailedCount = 0
	task.WaitingCount += int64(n)
	f.tasks[taskID] = task
	return n, nil
}

func (f *fakeAdminJobService) ClearFailedTask(_ context.Context, taskID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[taskID]
	if !ok {
		return 0, jobs.ErrUnknownTask
	}
	n := 0
	for id, item := range f.failed {
		if item.TaskID == taskID {
			delete(f.failed, id)
			n++
		}
	}
	task.FailedCount = 0
	f.tasks[taskID] = task
	return n, nil
}

func (f *fakeAdminJobService) RetryFailedJob(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	item, ok := f.failed[id]
	if !ok {
		return jobs.ErrJobNotFound
	}
	delete(f.failed, id)
	task := f.tasks[item.TaskID]
	if task.FailedCount > 0 {
		task.FailedCount--
	}
	task.WaitingCount++
	f.tasks[item.TaskID] = task
	return nil
}

func (f *fakeAdminJobService) DeleteFailedJob(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	item, ok := f.failed[id]
	if !ok {
		return jobs.ErrJobNotFound
	}
	if id == 11 {
		return jobs.ErrJobRunning
	}
	delete(f.failed, id)
	task := f.tasks[item.TaskID]
	if task.FailedCount > 0 {
		task.FailedCount--
	}
	f.tasks[item.TaskID] = task
	return nil
}

func TestAPI_AdminRBACAndJobsEndpoints(t *testing.T) {
	fakeJobs := newFakeAdminJobService()
	harness := setupTestRouter(t, config.Config{
		AllowRegistration: true,
		EnableAPI:         true,
	}, func(inj do.Injector) {
		do.OverrideValue[jobs.AdminService](inj, fakeJobs)
	})
	h := harness.Router.Handler

	// Unauthenticated -> 401
	rec := doJSON(t, h, http.MethodGet, "/api/v1/admin/jobs/overview", nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// First user becomes admin
	adminReg := doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "first_admin",
		"password": "super-secret-password",
	})
	require.Equal(t, http.StatusCreated, adminReg.Code)
	adminCookie := findCookie(adminReg.Result().Cookies(), "tan_session")
	require.NotNil(t, adminCookie)

	// Second user becomes regular user
	userReg := doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "normal_user",
		"password": "super-secret-password",
	})
	require.Equal(t, http.StatusCreated, userReg.Code)
	userCookie := findCookie(userReg.Result().Cookies(), "tan_session")
	require.NotNil(t, userCookie)

	// Regular user receives 403 Forbidden on admin endpoints
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/admin/jobs/overview", nil},
		{http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/run", map[string]string{"scope": "missing"}},
		{http.MethodPost, "/api/v1/admin/jobs/tasks/image_tagging/run", map[string]string{"scope": "missing"}},
		{http.MethodPost, "/api/v1/admin/jobs/tasks/vector_index_maintenance/run", map[string]string{"scope": "all"}},
		{http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/pause", nil},
		{http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/cancel-waiting", nil},
		{http.MethodDelete, "/api/v1/admin/jobs/tasks/image_variants/failed", nil},
	} {
		rec := doJSON(t, h, tc.method, tc.path, tc.body, userCookie)
		require.Equal(t, http.StatusForbidden, rec.Code, "%s %s", tc.method, tc.path)
	}

	// Admin can inspect overview including vector_index status
	rec = doJSON(t, h, http.MethodGet, "/api/v1/admin/jobs/overview", nil, adminCookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var overviewBody struct {
		Tasks      []json.RawMessage `json:"tasks"`
		FailedJobs []struct {
			ID         int64  `json:"id"`
			TaskID     string `json:"task_id"`
			Target     string `json:"target"`
			TargetKind string `json:"target_kind"`
		} `json:"failed_jobs"`
		VectorIndex *struct {
			Ready           bool  `json:"ready"`
			CurrentRowCount int64 `json:"current_row_count"`
			IndexedRowCount int64 `json:"indexed_row_count"`
			NeedsRebuild    bool  `json:"needs_rebuild"`
		} `json:"vector_index"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &overviewBody))
	assert.Len(t, overviewBody.Tasks, 3)
	require.NotNil(t, overviewBody.VectorIndex)
	assert.True(t, overviewBody.VectorIndex.Ready)
	assert.Equal(t, int64(42), overviewBody.VectorIndex.CurrentRowCount)

	byFailedID := make(map[int64]string, len(overviewBody.FailedJobs))
	for _, fj := range overviewBody.FailedJobs {
		byFailedID[fj.ID] = fj.TargetKind
	}
	assert.Equal(t, jobs.FailedJobTargetKindImage, byFailedID[10])
	assert.Equal(t, jobs.FailedJobTargetKindIndexForce, byFailedID[12])

	rec = doJSON(t, h, http.MethodPost, "/api/v1/admin/jobs/tasks/unknown/run", map[string]string{"scope": "missing"}, adminCookie)
	require.Equal(t, http.StatusNotFound, rec.Code)

	for _, runCase := range []struct {
		path  string
		scope string
	}{
		{"/api/v1/admin/jobs/tasks/image_variants/run", "missing"},
		{"/api/v1/admin/jobs/tasks/image_tagging/run", "all"},
		{"/api/v1/admin/jobs/tasks/vector_index_maintenance/run", "all"},
	} {
		rec = doJSON(t, h, http.MethodPost, runCase.path, map[string]string{"scope": runCase.scope}, adminCookie)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var runRes struct {
			Queued bool `json:"queued"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &runRes))
		assert.True(t, runRes.Queued)
	}

	rec = doJSON(t, h, http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/pause", nil, adminCookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = doJSON(t, h, http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/resume", nil, adminCookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = doJSON(t, h, http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/cancel-waiting", nil, adminCookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = doJSON(t, h, http.MethodDelete, "/api/v1/admin/jobs/failed/11", nil, adminCookie)
	require.Equal(t, http.StatusConflict, rec.Code)

	rec = doJSON(t, h, http.MethodPost, "/api/v1/admin/jobs/failed/10/retry", nil, adminCookie)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	rec = doJSON(t, h, http.MethodPost, "/api/v1/admin/jobs/failed/999/retry", nil, adminCookie)
	require.Equal(t, http.StatusNotFound, rec.Code)

	rec = doJSON(t, h, http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/retry-failed", nil, adminCookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = doJSON(t, h, http.MethodDelete, "/api/v1/admin/jobs/tasks/image_variants/failed", nil, adminCookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}
