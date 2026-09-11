package download

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"dl-go/internal/domain"
	"dl-go/internal/infrastructure/persistence"
)

const hashRe = "^[0-9a-f]{64}$"

// seedRepo returns a repository with one task registered, mirroring how the
// engine publishes progress through the repository port.
func seedRepo(t *testing.T, dir, id, url string) *persistence.JSONRepository {
	t.Helper()
	repo := persistence.NewJSONRepository(dir)
	require.NoError(t, repo.Add(&domain.DownloadTask{ID: id, URL: url, Status: domain.StatusPending}))
	return repo
}

// --- resolveFilename ---------------------------------------------------------

func TestResolveFilename_CleanURL(t *testing.T) {
	assert.Equal(t, "file.zip", resolveFilename("https://example.com/path/file.zip"))
}

func TestResolveFilename_SpacesAndQuotes(t *testing.T) {
	assert.Equal(t, "my_filequote.txt", resolveFilename("https://example.com/my file\"quote.txt"))
}

func TestResolveFilename_EmptyPath_UsesHash(t *testing.T) {
	got := resolveFilename("https://example.com/")
	assert.Len(t, got, 64)
	assert.Regexp(t, regexp.MustCompile(hashRe), got)
}

func TestResolveFilename_InvalidURL_UsesHash(t *testing.T) {
	got := resolveFilename("://not a url")
	assert.Len(t, got, 64)
	assert.Regexp(t, regexp.MustCompile(hashRe), got)
}

// --- Download ----------------------------------------------------------------

func TestDownload_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 1024)
		w.Header().Set("Content-Length", "1024")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer server.Close()

	dir := t.TempDir()
	repo := seedRepo(t, dir, "t1", server.URL+"/file.bin")
	engine := NewHTTPEngine(dir, repo)
	task := &domain.DownloadTask{ID: "t1", URL: server.URL + "/file.bin"}

	require.NoError(t, engine.Download(context.Background(), task))

	data, readErr := os.ReadFile(filepath.Join(dir, "file.bin"))
	require.NoError(t, readErr)
	assert.Len(t, data, 1024)
	assert.Equal(t, int64(1024), repo.GetTask("t1").TotalSize)
}

// TestDownload_PublishesSpeedAndDuration verifies the engine publishes a
// positive average speed and a non-negative elapsed duration on completion.
func TestDownload_PublishesSpeedAndDuration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 4096)
		w.Header().Set("Content-Length", "4096")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer server.Close()

	dir := t.TempDir()
	repo := seedRepo(t, dir, "t1", server.URL+"/file.bin")
	engine := NewHTTPEngine(dir, repo)
	task := &domain.DownloadTask{ID: "t1", URL: server.URL + "/file.bin"}

	require.NoError(t, engine.Download(context.Background(), task))

	got := repo.GetTask("t1")
	assert.Greater(t, got.Speed, 0.0)
	assert.GreaterOrEqual(t, got.Duration, int64(0))
	assert.Equal(t, int64(4096), got.Size)
	assert.Equal(t, int64(4096), got.TotalSize)
}

func TestDownload_HTTPErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	dir := t.TempDir()
	repo := seedRepo(t, dir, "t1", server.URL+"/file.bin")
	engine := NewHTTPEngine(dir, repo)
	task := &domain.DownloadTask{ID: "t1", URL: server.URL + "/file.bin"}

	err := engine.Download(context.Background(), task)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "http status: 500")

	info, statErr := os.Stat(filepath.Join(dir, "file.bin"))
	require.NoError(t, statErr)
	assert.Equal(t, int64(0), info.Size())
}

func TestDownload_Resume_PartialContent(t *testing.T) {
	body := make([]byte, 1024)
	for i := range body {
		body[i] = byte(i)
	}
	const n = 256
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file.bin"), body[:n], 0o644))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			w.Header().Set("Content-Range", "bytes 256-1023/1024")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(body[n:])
			return
		}
		w.Header().Set("Content-Length", "1024")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer server.Close()

	repo := seedRepo(t, dir, "t1", server.URL+"/file.bin")
	engine := NewHTTPEngine(dir, repo)
	task := &domain.DownloadTask{ID: "t1", URL: server.URL + "/file.bin"}

	require.NoError(t, engine.Download(context.Background(), task))

	data, readErr := os.ReadFile(filepath.Join(dir, "file.bin"))
	require.NoError(t, readErr)
	assert.Equal(t, body, data)
	assert.Equal(t, int64(1024), repo.GetTask("t1").TotalSize)
}

func TestDownload_Resume_NotSatisfiable(t *testing.T) {
	body := make([]byte, 1024)
	for i := range body {
		body[i] = byte(i)
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file.bin"), body, 0o644))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer server.Close()

	repo := seedRepo(t, dir, "t1", server.URL+"/file.bin")
	engine := NewHTTPEngine(dir, repo)
	task := &domain.DownloadTask{ID: "t1", URL: server.URL + "/file.bin"}

	err := engine.Download(context.Background(), task)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "http status: 416")
}

func TestDownload_Resume_NoRangeSupport(t *testing.T) {
	body := make([]byte, 1024)
	for i := range body {
		body[i] = byte(i)
	}
	const n = 256
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file.bin"), body[:n], 0o644))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1024")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer server.Close()

	repo := seedRepo(t, dir, "t1", server.URL+"/file.bin")
	engine := NewHTTPEngine(dir, repo)
	task := &domain.DownloadTask{ID: "t1", URL: server.URL + "/file.bin"}

	require.NoError(t, engine.Download(context.Background(), task))

	data, readErr := os.ReadFile(filepath.Join(dir, "file.bin"))
	require.NoError(t, readErr)
	assert.Equal(t, body, data)
}

func TestSetRateLimit_RecreatesLimiter(t *testing.T) {
	engine := NewHTTPEngine(t.TempDir(), persistence.NewJSONRepository(t.TempDir()))
	engine.SetRateLimit(0) // falls back to default, must not panic
	engine.SetRateLimit(5 * 1024 * 1024)
	assert.NotNil(t, engine.limiter)
}

func TestDownload_ContextCancel_ReturnsError(t *testing.T) {
	started := make(chan struct{})
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 1000))
		close(started)
		<-done
	}))
	defer server.Close()

	dir := t.TempDir()
	repo := seedRepo(t, dir, "t1", server.URL+"/file.bin")
	engine := NewHTTPEngine(dir, repo)
	task := &domain.DownloadTask{ID: "t1", URL: server.URL + "/file.bin"}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	err := engine.Download(ctx, task)
	close(done)
	require.Error(t, err)
}
