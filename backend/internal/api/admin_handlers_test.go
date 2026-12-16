package api_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/samber/do/v2"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/jobs"
)

type fakeAdminJobService struct {
	mu     sync.Mutex
	task   jobs.TaskSummary
	failed map[int64]jobs.FailedJobItem
}

func newFakeAdminJobService() *fakeAdminJobService {
	now := time.Now().UTC()
	return &fakeAdminJobService{
		task: jobs.TaskSummary{
			ID:           jobs.TaskImageVariants,
			ActiveCount:  0,
			WaitingCount: 2,
			FailedCount:  1,
			Paused:       false,
		},
		failed: map[int64]jobs.FailedJobItem{
			10: {
				ID:          10,
				TaskID:      jobs.TaskImageVariants,
				Target:      "broken.png",
				Error:       "decode error",
				FailedAt:    now,
				Attempts:    5,
				MaxAttempts: 5,
			},
			11: {
				ID:          11,
				TaskID:      jobs.TaskImageVariants,
				Target:      "running.png",
				Error:       "in progress",
				FailedAt:    now,
				Attempts:    1,
				MaxAttempts: 5,
			},
		},
	}
}

func (f *fakeAdminJobService) GetOverview(_ context.Context) (*jobs.Overview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := make([]jobs.FailedJobItem, 0, len(f.failed))
	for _, item := range f.failed {
		list = append(list, item)
	}
	return &jobs.Overview{
		Tasks:      []jobs.TaskSummary{f.task},
		FailedJobs: list,
	}, nil
}

func (f *fakeAdminJobService) RunTask(_ context.Context, taskID, scope string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if taskID != jobs.TaskImageVariants {
		return 0, jobs.ErrUnknownTask
	}
	if scope != jobs.RunScopeMissing && scope != jobs.RunScopeAll {
		return 0, jobs.ErrInvalidScope
	}
	f.task.WaitingCount += 3
	return 3, nil
}

func (f *fakeAdminJobService) PauseTask(_ context.Context, taskID string) (*jobs.TaskSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if taskID != jobs.TaskImageVariants {
		return nil, jobs.ErrUnknownTask
	}
	f.task.Paused = true
	cp := f.task
	return &cp, nil
}

func (f *fakeAdminJobService) ResumeTask(_ context.Context, taskID string) (*jobs.TaskSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if taskID != jobs.TaskImageVariants {
		return nil, jobs.ErrUnknownTask
	}
	f.task.Paused = false
	cp := f.task
	return &cp, nil
}

func (f *fakeAdminJobService) CancelWaitingTask(_ context.Context, taskID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if taskID != jobs.TaskImageVariants {
		return 0, jobs.ErrUnknownTask
	}
	n := int(f.task.WaitingCount)
	f.task.WaitingCount = 0
	return n, nil
}

func (f *fakeAdminJobService) RetryFailedTask(_ context.Context, taskID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if taskID != jobs.TaskImageVariants {
		return 0, jobs.ErrUnknownTask
	}
	n := len(f.failed)
	clear(f.failed)
	f.task.FailedCount = 0
	f.task.WaitingCount += int64(n)
	return n, nil
}

func (f *fakeAdminJobService) ClearFailedTask(_ context.Context, taskID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if taskID != jobs.TaskImageVariants {
		return 0, jobs.ErrUnknownTask
	}
	n := len(f.failed)
	clear(f.failed)
	f.task.FailedCount = 0
	return n, nil
}

func (f *fakeAdminJobService) RetryFailedJob(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.failed[id]; !ok {
		return jobs.ErrJobNotFound
	}
	delete(f.failed, id)
	f.task.FailedCount = int64(len(f.failed))
	f.task.WaitingCount++
	return nil
}

func (f *fakeAdminJobService) DeleteFailedJob(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.failed[id]; !ok {
		return jobs.ErrJobNotFound
	}
	if id == 11 {
		return jobs.ErrJobRunning
	}
	delete(f.failed, id)
	f.task.FailedCount = int64(len(f.failed))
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
		{http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/pause", nil},
		{http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/cancel-waiting", nil},
		{http.MethodDelete, "/api/v1/admin/jobs/tasks/image_variants/failed", nil},
	} {
		rec := doJSON(t, h, tc.method, tc.path, tc.body, userCookie)
		require.Equal(t, http.StatusForbidden, rec.Code, "%s %s", tc.method, tc.path)
	}

	// Admin can inspect overview, run tasks, pause/resume, cancel waiting, retry/delete failed jobs
	rec = doJSON(t, h, http.MethodGet, "/api/v1/admin/jobs/overview", nil, adminCookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = doJSON(t, h, http.MethodPost, "/api/v1/admin/jobs/tasks/unknown/run", map[string]string{"scope": "missing"}, adminCookie)
	require.Equal(t, http.StatusNotFound, rec.Code)

	rec = doJSON(t, h, http.MethodPost, "/api/v1/admin/jobs/tasks/image_variants/run", map[string]string{"scope": "missing"}, adminCookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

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
