package application

import (
	"context"
	"errors"
	"regexp"
	"strconv"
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

// attempts returns how many Download calls the engine has served.
func (e *fakeEngine) attempts() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls
}

// limit returns the last rate limit the engine was given.
func (e *fakeEngine) limit() int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rateLimit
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

// TestSetSpeed_ClampsAndRecordsRateLimit verifies normalization (non-positive
// means unlimited, high values clamp) and throttle application.
func TestSetSpeed_ClampsAndRecordsRateLimit(t *testing.T) {
	eng := &fakeEngine{}
	svc := NewDownloadService(newFakeRepo(), eng, 2, time.Millisecond)
	assert.Equal(t, 5.0, svc.SetSpeed(5))
	assert.Equal(t, int64(5*1024*1024), eng.limit())
	assert.Equal(t, 1000.0, svc.SetSpeed(5000)) // clamps to max
	assert.Equal(t, int64(1000*1024*1024), eng.limit())
	assert.Equal(t, UnlimitedSpeedMBPS, svc.SetSpeed(-3)) // unlimited sentinel
	assert.LessOrEqual(t, eng.limit(), int64(0))
	assert.Equal(t, UnlimitedSpeedMBPS, svc.SetSpeed(0)) // 0 means unlimited too
	assert.LessOrEqual(t, eng.limit(), int64(0))
}

// TestSetRetryPolicy_AppliesToNewTasks verifies a runtime retry policy change
// is picked up by tasks the loop starts afterwards.
func TestSetRetryPolicy_AppliesToNewTasks(t *testing.T) {
	eng := &fakeEngine{fn: func(ctx context.Context, call int, task *domain.DownloadTask) error {
		return errors.New("boom")
	}}
	svc := NewDownloadService(newFakeRepo(), eng, 2, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)

	svc.SetRetryPolicy(0, 0) // no retries: exactly one attempt
	require.NoError(t, svc.Enqueue(ctx, "https://example.com/a"))
	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/a")
		return status == domain.StatusFailed
	}, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, 1, eng.attempts())
}

// TestNewID_UUIDv7 verifies generated IDs are UUIDv7: RFC 9562 layout with a
// version-7 nibble, RFC 4122 variant bits, and a Unix millisecond timestamp in
// the leading 48 bits.
func TestNewID_UUIDv7(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	seen := make(map[string]struct{}, 1000)
	for i := 0; i < 1000; i++ {
		id := newID()
		assert.Regexp(t, re, id)
		seen[id] = struct{}{}

		// Leading 48 bits: a Unix ms timestamp close to now (hex digits before
		// the first hyphen plus the 4 after it).
		ts, err := strconv.ParseInt(id[:8]+id[9:13], 16, 64)
		require.NoError(t, err)
		assert.WithinDuration(t, time.Now(), time.UnixMilli(ts), 5*time.Second)
	}
	assert.Len(t, seen, 1000) // no collisions
}

// TestQueue_DedupeByTaskID verifies a task pushed twice — the startup restore
// and Enqueue racing on the same task — is only queued once.
func TestQueue_DedupeByTaskID(t *testing.T) {
	svc := NewDownloadService(newFakeRepo(), &fakeEngine{}, 2, time.Millisecond)
	task := &domain.DownloadTask{ID: "x", URL: "https://example.com/a", Status: domain.StatusPending}
	assert.True(t, svc.queue(task))
	assert.False(t, svc.queue(task)) // duplicate push dropped
	assert.Len(t, svc.ch, 1)
	svc.unqueue(task.ID)
	assert.True(t, svc.queue(task)) // re-queueable after removal
}

// TestRun_CancelQueuedTask_NotDownloaded verifies cancelling a task that is
// still queued prevents it from being downloaded later (regression: the loop
// used to download cancelled tasks, leaving orphan files on disk).
func TestRun_CancelQueuedTask_NotDownloaded(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	downloaded := map[string]int{}
	eng := &fakeEngine{fn: func(ctx context.Context, call int, task *domain.DownloadTask) error {
		if task.URL == "https://example.com/block" {
			<-release // hold the loop on the first task
		} else {
			mu.Lock()
			downloaded[task.URL]++
			mu.Unlock()
		}
		return nil
	}}
	svc := NewDownloadService(newFakeRepo(), eng, 2, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)

	require.NoError(t, svc.Enqueue(ctx, "https://example.com/block"))
	require.NoError(t, svc.Enqueue(ctx, "https://example.com/second"))
	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/block")
		return status == domain.StatusDownloading
	}, 2*time.Second, 5*time.Millisecond)

	id2, _ := findStatus(svc, "https://example.com/second")
	require.NoError(t, svc.Cancel(id2))
	close(release)

	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/block")
		return status == domain.StatusCompleted
	}, 2*time.Second, 5*time.Millisecond)
	assert.Never(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return downloaded["https://example.com/second"] > 0
	}, 200*time.Millisecond, 20*time.Millisecond)
}

// TestRun_ResumeRacesPauseShutdown verifies a Resume racing the winding-down
// of a paused iteration still ends up downloading the task (regression: the
// queue dedupe could drop the resume push and the shutdown handler could
// clobber the pending status).
func TestRun_ResumeRacesPauseShutdown(t *testing.T) {
	entered := make(chan struct{})
	var once sync.Once
	eng := &fakeEngine{fn: func(ctx context.Context, call int, task *domain.DownloadTask) error {
		if call == 1 {
			once.Do(func() { close(entered) })
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
				return errors.New("engine timed out waiting for cancellation")
			}
		}
		return nil
	}}
	svc := NewDownloadService(newFakeRepo(), eng, 2, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)

	require.NoError(t, svc.Enqueue(ctx, "https://example.com/a"))
	<-entered
	id, _ := findStatus(svc, "https://example.com/a")
	require.NoError(t, svc.Pause(id))
	require.NoError(t, svc.Resume(id)) // races the first iteration's shutdown

	require.Eventually(t, func() bool {
		_, status := findStatus(svc, "https://example.com/a")
		return status == domain.StatusCompleted
	}, 2*time.Second, 5*time.Millisecond)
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
