package presentation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"dl-go/internal/application"
	"dl-go/internal/config"
	"dl-go/internal/domain"
)

// fakeRepo is an in-memory domain.TaskRepository for hermetic handler tests.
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

// fakeEngine is a domain.DownloadEngine that never downloads.
type fakeEngine struct {
	mu        sync.Mutex
	rateLimit int64
}

func (e *fakeEngine) Download(ctx context.Context, task *domain.DownloadTask) error { return nil }

func (e *fakeEngine) SetRateLimit(bytesPerSec int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rateLimit = bytesPerSec
}

// limit returns the last rate limit the engine was given.
func (e *fakeEngine) limit() int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rateLimit
}

// failingEngine always fails and counts attempts.
type failingEngine struct {
	mu    sync.Mutex
	calls int
}

func (e *failingEngine) Download(ctx context.Context, task *domain.DownloadTask) error {
	e.mu.Lock()
	e.calls++
	e.mu.Unlock()
	return errors.New("boom")
}

func (e *failingEngine) SetRateLimit(int64) {}

func (e *failingEngine) attempts() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls
}

// newServer builds a server wired to in-memory fakes and a temp-dir config.
func newServer(t *testing.T) (*Server, *fakeRepo, *config.Config) {
	t.Helper()
	repo := newFakeRepo()
	eng := &fakeEngine{}
	svc := application.NewDownloadService(repo, eng, 8, 0)
	cfg := config.Default()
	cfg.DataDir = t.TempDir() // ensure cfg.Save never writes into the tree
	return NewServer(svc, cfg), repo, cfg
}

// do issues a request against the handler and returns the recorder.
func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var rdr *bytes.Reader
	if body == "" {
		rdr = bytes.NewReader(nil)
	} else {
		rdr = bytes.NewReader([]byte(body))
	}
	req := httptest.NewRequest(method, path, rdr)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// addURL enqueues a URL and returns its generated ID (looked up from the list).
func addURL(t *testing.T, h http.Handler, url string) string {
	t.Helper()
	rec := do(h, http.MethodPost, "/api/downloads", `{"urls":["`+url+`"]}`)
	require.Equal(t, http.StatusOK, rec.Code)
	return getID(t, h, url)
}

// getID returns the ID of the task whose URL matches, via GET /api/downloads.
func getID(t *testing.T, h http.Handler, url string) string {
	t.Helper()
	rec := do(h, http.MethodGet, "/api/downloads", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var tasks []*domain.DownloadTask
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tasks))
	for _, ts := range tasks {
		if ts.URL == url {
			return ts.ID
		}
	}
	return ""
}

func TestHandleList_Empty(t *testing.T) {
	s, _, _ := newServer(t)
	rec := do(s.Handler(), http.MethodGet, "/api/downloads", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var tasks []any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tasks))
	assert.Empty(t, tasks)
}

func TestHandleAdd_AddsAndReports(t *testing.T) {
	s, _, _ := newServer(t)
	url := "https://example.com/a"
	rec := do(s.Handler(), http.MethodPost, "/api/downloads", `{"urls":["`+url+`"]}`)
	require.Equal(t, http.StatusOK, rec.Code)
	var resp struct {
		Added  []string `json:"added"`
		Errors []string `json:"errors"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Contains(t, resp.Added, url)
	assert.Empty(t, resp.Errors)
	assert.NotEmpty(t, getID(t, s.Handler(), url))
}

func TestHandleAdd_BadJSON(t *testing.T) {
	s, _, _ := newServer(t)
	rec := do(s.Handler(), http.MethodPost, "/api/downloads", "not json")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestHandleAdd_DuplicateReportedAsError(t *testing.T) {
	s, _, _ := newServer(t)
	url := "https://example.com/a"
	addURL(t, s.Handler(), url)
	rec := do(s.Handler(), http.MethodPost, "/api/downloads", `{"urls":["`+url+`"]}`)
	require.Equal(t, http.StatusOK, rec.Code)
	var resp struct {
		Added  []string `json:"added"`
		Errors []string `json:"errors"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Empty(t, resp.Added)
	require.Len(t, resp.Errors, 1)
	assert.Contains(t, resp.Errors[0], url)
	assert.Contains(t, resp.Errors[0], "duplicate")
}

func TestHandleCancel_Removes(t *testing.T) {
	s, _, _ := newServer(t)
	url := "https://example.com/a"
	id := addURL(t, s.Handler(), url)
	rec := do(s.Handler(), http.MethodDelete, "/api/downloads/"+id, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, getID(t, s.Handler(), url))
}

func TestHandleCancel_NotFound(t *testing.T) {
	s, _, _ := newServer(t)
	rec := do(s.Handler(), http.MethodDelete, "/api/downloads/nope", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestHandlePause_Success(t *testing.T) {
	s, repo, _ := newServer(t)
	url := "https://example.com/a"
	id := addURL(t, s.Handler(), url)
	repo.SetStatus(id, domain.StatusDownloading, "")
	rec := do(s.Handler(), http.MethodPost, "/api/downloads/"+id+"/pause", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, domain.StatusPaused, repo.GetTask(id).Status)
}

func TestHandlePause_NotFound(t *testing.T) {
	s, _, _ := newServer(t)
	rec := do(s.Handler(), http.MethodPost, "/api/downloads/nope/pause", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// TestHandlePause_NotDownloading_Returns400 verifies pausing a non-downloading task is 400.
func TestHandlePause_NotDownloading_Returns400(t *testing.T) {
	s, repo, _ := newServer(t)
	url := "https://example.com/a"
	id := addURL(t, s.Handler(), url) // pending
	rec := do(s.Handler(), http.MethodPost, "/api/downloads/"+id+"/pause", "")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, domain.StatusPending, repo.GetTask(id).Status) // unchanged
}

func TestHandleResume_Success(t *testing.T) {
	s, repo, _ := newServer(t)
	url := "https://example.com/a"
	id := addURL(t, s.Handler(), url)
	repo.SetStatus(id, domain.StatusPaused, "")
	rec := do(s.Handler(), http.MethodPost, "/api/downloads/"+id+"/resume", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, domain.StatusPending, repo.GetTask(id).Status)
}

func TestHandleSetSpeed_Clamps(t *testing.T) {
	s, _, cfg := newServer(t)
	rec := do(s.Handler(), http.MethodPatch, "/api/config", `{"speed_limit_mbps":2000}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 1000.0, cfg.SpeedLimitMBPS) // clamped, not rejected
}

// TestHandleSetSpeed_Unlimited verifies the -1 sentinel (the UI's "No limit"
// button) persists as-is and leaves the engine unthrottled.
func TestHandleSetSpeed_Unlimited(t *testing.T) {
	eng := &fakeEngine{}
	svc := application.NewDownloadService(newFakeRepo(), eng, 8, 0)
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	s := NewServer(svc, cfg)

	rec := do(s.Handler(), http.MethodPatch, "/api/config", `{"speed_limit_mbps":-1}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, -1.0, cfg.SpeedLimitMBPS)
	assert.LessOrEqual(t, eng.limit(), int64(0))
}

// TestHandleSetSpeed_ZeroIsUnlimited verifies 0 normalizes to the unlimited
// sentinel instead of silently meaning "default 10 MB/s".
func TestHandleSetSpeed_ZeroIsUnlimited(t *testing.T) {
	eng := &fakeEngine{}
	svc := application.NewDownloadService(newFakeRepo(), eng, 8, 0)
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	s := NewServer(svc, cfg)

	rec := do(s.Handler(), http.MethodPatch, "/api/config", `{"speed_limit_mbps":0}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, -1.0, cfg.SpeedLimitMBPS)
	assert.LessOrEqual(t, eng.limit(), int64(0))
}

// TestHandleUpdateConfig_RetryPolicyAppliesWithoutRestart verifies a patched
// retry policy reaches the running service: the next task uses the new attempt
// count instead of the one from startup.
func TestHandleUpdateConfig_RetryPolicyAppliesWithoutRestart(t *testing.T) {
	eng := &failingEngine{}
	svc := application.NewDownloadService(newFakeRepo(), eng, 8, 0)
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.RetryBaseDelayMS = 0 // keep backoff instant, matching the service's policy
	s := NewServer(svc, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)
	h := s.Handler()

	// Default policy: 8 retries -> 9 attempts before the task fails.
	addURL(t, h, "https://example.com/one")
	require.Eventually(t, func() bool { return eng.attempts() == 9 }, 2*time.Second, 5*time.Millisecond)

	// Patch to 1 retry; a new task must now make exactly 2 attempts.
	rec := do(h, http.MethodPatch, "/api/config", `{"max_retries":1}`)
	require.Equal(t, http.StatusOK, rec.Code)
	addURL(t, h, "https://example.com/two")
	require.Eventually(t, func() bool { return eng.attempts() == 11 }, 2*time.Second, 5*time.Millisecond)
}

// TestHandleConfig_ConcurrentGetPatch is a regression test for a data race
// between config readers and writers. Run under -race.
func TestHandleConfig_ConcurrentGetPatch(t *testing.T) {
	s, _, _ := newServer(t)
	h := s.Handler()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := do(h, http.MethodGet, "/api/config", "")
			assert.Equal(t, http.StatusOK, rec.Code)
			rec = do(h, http.MethodPatch, "/api/config", `{"speed_limit_mbps":5}`)
			assert.Equal(t, http.StatusOK, rec.Code)
		}()
	}
	wg.Wait()
}

func TestHandleGetConfig(t *testing.T) {
	s, _, _ := newServer(t)
	rec := do(s.Handler(), http.MethodGet, "/api/config", "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "speed_limit_mbps")
	assert.Contains(t, body, "port")
}

func TestHandleUpdateConfig_AppliesAndPersists(t *testing.T) {
	s, _, cfg := newServer(t)
	rec := do(s.Handler(), http.MethodPatch, "/api/config", `{"speed_limit_mbps":7}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 7.0, cfg.SpeedLimitMBPS)
	// Persisted to config.json in the temp dir.
	got, err := config.Load(cfg.DataDir)
	require.NoError(t, err)
	assert.Equal(t, 7.0, got.SpeedLimitMBPS)
}

func TestHandleIndex(t *testing.T) {
	s, _, _ := newServer(t)
	rec := do(s.Handler(), http.MethodGet, "/", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, strings.Contains(rec.Header().Get("Content-Type"), "text/html"))
	assert.NotEmpty(t, rec.Body.String())
}
