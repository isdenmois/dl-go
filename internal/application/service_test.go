package application

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"dl-go/internal/domain"
)

// fakeRepo is an in-memory domain.TaskRepository implementing the real
// transition/dedupe semantics so the service can be tested in isolation.
type fakeRepo struct {
	mu    sync.RWMutex
	tasks map[string]*domain.DownloadTask
	order []string
}

func newFakeRepo() *fakeRepo { return &fakeRepo{tasks: make(map[string]*domain.DownloadTask)} }

func (r *fakeRepo) Add(t *domain.DownloadTask) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ex := range r.tasks {
		if ex.URL == t.URL {
			return domain.ErrDuplicate
		}
	}
	r.tasks[t.ID] = t
	r.order = append(r.order, t.ID)
	return nil
}

func (r *fakeRepo) GetStatus() []*domain.DownloadTask {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*domain.DownloadTask, 0, len(r.order))
	for _, id := range r.order {
		if t, ok := r.tasks[id]; ok {
			cp := *t
			out = append(out, &cp)
		}
	}
	return out
}

func (r *fakeRepo) GetTask(id string) *domain.DownloadTask {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if t, ok := r.tasks[id]; ok {
		cp := *t
		return &cp
	}
	return nil
}

func (r *fakeRepo) SetProgress(id string, size, totalSize int64, speedMBPS float64, durationMS int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tasks[id]; ok {
		t.Size = size
		t.TotalSize = totalSize
		t.Speed = speedMBPS
		t.Duration = durationMS
	}
}

func (r *fakeRepo) SetRetries(id string, retries int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tasks[id]; ok {
		t.Retries = retries
	}
}

func (r *fakeRepo) SetStatus(id string, status domain.Status, errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tasks[id]; ok {
		t.Status = status
		t.Error = errMsg
	}
}

func (r *fakeRepo) SetFilename(id, filename string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tasks[id]; ok {
		t.Filename = filename
	}
}

func (r *fakeRepo) Pause(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tasks[id]
	if !ok {
		return domain.ErrNotFound
	}
	return t.TransitionTo(domain.StatusPaused)
}

func (r *fakeRepo) Resume(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tasks[id]
	if !ok {
		return domain.ErrNotFound
	}
	if t.Status == domain.StatusFailed {
		t.Retries = 0
		t.Error = ""
	}
	return t.TransitionTo(domain.StatusPending)
}

func (r *fakeRepo) Cancel(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tasks[id]; !ok {
		return domain.ErrNotFound
	}
	delete(r.tasks, id)
	for i, oid := range r.order {
		if oid == id {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	return nil
}

func (r *fakeRepo) Save() error { return nil }
func (r *fakeRepo) Load() error { return nil }

// fakeEngine is a domain.DownloadEngine whose behavior is driven by fn.
type fakeEngine struct {
	mu        sync.Mutex
	calls     int
	fn        func(ctx context.Context, call int, task *domain.DownloadTask) error
	rateLimit int64
}

func (e *fakeEngine) Download(ctx context.Context, task *domain.DownloadTask) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	if e.fn == nil {
		return nil
	}
	return e.fn(ctx, e.calls, task)
}

func (e *fakeEngine) SetRateLimit(bytesPerSec int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rateLimit = bytesPerSec
}

func findStatus(svc *DownloadService, url string) (string, domain.Status) {
	for _, ts := range svc.Status() {
		if ts.URL == url {
			return ts.ID, ts.Status
		}
	}
	return "", ""
}

// TestEnqueue_Valid verifies a valid URL is accepted and queued as pending.
func TestEnqueue_Valid(t *testing.T) {
	svc := NewDownloadService(newFakeRepo(), &fakeEngine{}, 2, time.Millisecond)
	ctx := context.Background()
	require.NoError(t, svc.Enqueue(ctx, "https://example.com/a"))
	id, status := findStatus(svc, "https://example.com/a")
	require.NotEmpty(t, id)
	assert.Equal(t, domain.StatusPending, status)
}

// TestEnqueue_EmptyURL verifies an empty URL is rejected.
func TestEnqueue_EmptyURL(t *testing.T) {
	svc := NewDownloadService(newFakeRepo(), &fakeEngine{}, 2, time.Millisecond)
	err := svc.Enqueue(context.Background(), "")
	require.ErrorIs(t, err, domain.ErrEmptyURL)
}

// TestEnqueue_Duplicate verifies an active duplicate is rejected.
func TestEnqueue_Duplicate(t *testing.T) {
	svc := NewDownloadService(newFakeRepo(), &fakeEngine{}, 2, time.Millisecond)
	ctx := context.Background()
	require.NoError(t, svc.Enqueue(ctx, "https://example.com/a"))
	err := svc.Enqueue(ctx, "https://example.com/a")
	require.ErrorIs(t, err, domain.ErrDuplicate)
}

// TestPause_NotDownloading_ReturnsError verifies pausing a pending task errors.
func TestPause_NotDownloading_ReturnsError(t *testing.T) {
	svc := NewDownloadService(newFakeRepo(), &fakeEngine{}, 2, time.Millisecond)
	require.NoError(t, svc.Enqueue(context.Background(), "https://example.com/a"))
	id, _ := findStatus(svc, "https://example.com/a")
	require.ErrorIs(t, svc.Pause(id), domain.ErrInvalidState)
}

// TestResume_NotPausedOrFailed_ReturnsError verifies resuming a pending task errors.
func TestResume_NotPausedOrFailed_ReturnsError(t *testing.T) {
	svc := NewDownloadService(newFakeRepo(), &fakeEngine{}, 2, time.Millisecond)
	require.NoError(t, svc.Enqueue(context.Background(), "https://example.com/a"))
	id, _ := findStatus(svc, "https://example.com/a")
	require.ErrorIs(t, svc.Resume(id), domain.ErrInvalidState)
}

// TestCancel_NotFound_ReturnsError verifies cancelling a missing task errors.
func TestCancel_NotFound_ReturnsError(t *testing.T) {
	svc := NewDownloadService(newFakeRepo(), &fakeEngine{}, 2, time.Millisecond)
	require.ErrorIs(t, svc.Cancel("nope"), domain.ErrNotFound)
}

// TestSetSpeed_ClampsAndRecordsRateLimit verifies clamping and throttle application.
func TestSetSpeed_ClampsAndRecordsRateLimit(t *testing.T) {
	eng := &fakeEngine{}
	svc := NewDownloadService(newFakeRepo(), eng, 2, time.Millisecond)
	svc.SetSpeed(5)
	assert.Equal(t, int64(5*1024*1024), eng.rateLimit)
	svc.SetSpeed(5000) // clamps to 1000
	assert.Equal(t, int64(1000*1024*1024), eng.rateLimit)
	svc.SetSpeed(-3) // clamps to 0
	assert.Equal(t, int64(0), eng.rateLimit)
}

// TestRun_Completes verifies the loop downloads to completion with a succeeding engine.
func TestRun_Completes(t *testing.T) {
	eng := &fakeEngine{}
	svc := NewDownloadService(newFakeRepo(), eng, 2, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)

	require.NoError(t, svc.Enqueue(ctx, "https://example.com/a"))
	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/a")
		return status == domain.StatusCompleted
	}, 2*time.Second, 5*time.Millisecond)
}

// TestRun_ResumeRestoredTasks verifies that Run re-queues the non-terminal tasks
// present at startup (pending, paused) so they resume on their own, while terminal
// tasks (failed, completed) are left untouched.
func TestRun_ResumeRestoredTasks(t *testing.T) {
	repo := newFakeRepo()
	for _, tc := range []struct {
		id     string
		url    string
		status domain.Status
	}{
		{"p1", "https://example.com/pending", domain.StatusPending},
		{"pa1", "https://example.com/paused", domain.StatusPaused},
		{"f1", "https://example.com/failed", domain.StatusFailed},
		{"c1", "https://example.com/completed", domain.StatusCompleted},
	} {
		require.NoError(t, repo.Add(&domain.DownloadTask{ID: tc.id, URL: tc.url, Status: tc.status}))
	}

	svc := NewDownloadService(repo, &fakeEngine{}, 2, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)

	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/pending")
		return status == domain.StatusCompleted
	}, 2*time.Second, 5*time.Millisecond)
	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/paused")
		return status == domain.StatusCompleted
	}, 2*time.Second, 5*time.Millisecond)

	_, failedStatus := findStatus(svc, "https://example.com/failed")
	assert.Equal(t, domain.StatusFailed, failedStatus)
	_, completedStatus := findStatus(svc, "https://example.com/completed")
	assert.Equal(t, domain.StatusCompleted, completedStatus)
}

// TestRun_RetryThenSuccess verifies recovery after a transient failure.
func TestRun_RetryThenSuccess(t *testing.T) {
	eng := &fakeEngine{fn: func(ctx context.Context, call int, task *domain.DownloadTask) error {
		if call == 1 {
			return errors.New("transient")
		}
		return nil
	}}
	svc := NewDownloadService(newFakeRepo(), eng, 3, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)

	require.NoError(t, svc.Enqueue(ctx, "https://example.com/a"))
	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/a")
		return status == domain.StatusCompleted
	}, 2*time.Second, 5*time.Millisecond)
}

// TestRun_FailsAfterRetries verifies an always-failing engine ends in failed.
func TestRun_FailsAfterRetries(t *testing.T) {
	eng := &fakeEngine{fn: func(ctx context.Context, call int, task *domain.DownloadTask) error {
		return errors.New("boom")
	}}
	svc := NewDownloadService(newFakeRepo(), eng, 2, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)

	require.NoError(t, svc.Enqueue(ctx, "https://example.com/a"))
	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/a")
		return status == domain.StatusFailed
	}, 2*time.Second, 5*time.Millisecond)

	for _, ts := range svc.Status() {
		if ts.URL == "https://example.com/a" {
			assert.Contains(t, ts.Error, "failed after 2 retries")
		}
	}
}

// TestRun_ContextCancel_Pauses verifies pausing mid-download ends in paused.
func TestRun_ContextCancel_Pauses(t *testing.T) {
	eng := &fakeEngine{fn: func(ctx context.Context, call int, task *domain.DownloadTask) error {
		<-ctx.Done()
		return context.Canceled
	}}
	svc := NewDownloadService(newFakeRepo(), eng, 2, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)

	require.NoError(t, svc.Enqueue(ctx, "https://example.com/a"))
	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/a")
		return status == domain.StatusDownloading
	}, 2*time.Second, 5*time.Millisecond)

	id, _ := findStatus(svc, "https://example.com/a")
	require.NoError(t, svc.Pause(id))
	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/a")
		return status == domain.StatusPaused
	}, 2*time.Second, 5*time.Millisecond)
}
