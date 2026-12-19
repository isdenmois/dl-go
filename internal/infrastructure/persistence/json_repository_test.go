package persistence

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"dl-go/internal/domain"
)

// task builds a task with a unique ID and URL for repository tests.
func task(id, url string) *domain.DownloadTask {
	return &domain.DownloadTask{ID: id, URL: url, Status: domain.StatusPending}
}

// TestSaveLoad_RoundTrip verifies Save persists and a fresh repository loads the tasks.
// Live in-memory progress is preserved; persisted state drops derived fields and
// completed tasks.
func TestSaveLoad_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	repo := NewJSONRepository(dir)
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	require.NoError(t, repo.Add(task("b", "https://example.com/b")))
	repo.SetProgress("a", 100, 1000, 0, 0)
	repo.SetStatus("b", domain.StatusCompleted, "")

	// live in-memory tracking is preserved
	assert.Equal(t, int64(100), repo.GetTask("a").Size)
	assert.Equal(t, int64(1000), repo.GetTask("a").TotalSize)

	require.NoError(t, repo.Save())

	loaded := NewJSONRepository(dir)
	require.NoError(t, loaded.Load())

	status := loaded.GetStatus()
	require.Len(t, status, 1) // completed task "b" is not persisted
	byID := map[string]*domain.DownloadTask{}
	for _, ts := range status {
		byID[ts.ID] = ts
	}
	a := byID["a"]
	assert.Equal(t, domain.StatusPending, a.Status)
	assert.Equal(t, "https://example.com/a", a.URL)
	assert.Equal(t, int64(0), a.Size)      // not persisted
	assert.Equal(t, int64(0), a.TotalSize) // not persisted
}

// TestSave_ExcludesDroppedFieldsAndCompleted verifies the on-disk state.json omits
// derived/progress fields and completed tasks.
func TestSave_ExcludesDroppedFieldsAndCompleted(t *testing.T) {
	dir := t.TempDir()
	repo := NewJSONRepository(dir)
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	repo.SetProgress("a", 100, 1000, 0, 0)
	require.NoError(t, repo.Add(task("b", "https://example.com/b")))
	repo.SetStatus("b", domain.StatusCompleted, "")
	require.NoError(t, repo.Save())

	data, err := os.ReadFile(filepath.Join(dir, "state", "state.json"))
	require.NoError(t, err)
	text := string(data)

	for _, forbidden := range []string{
		`"size"`, `"retries"`, `"duration_ms"`,
		`"speed_mbps"`, `"total_size"`, `"speed_limit_mbps"`,
	} {
		assert.NotContains(t, text, forbidden, "state.json must not carry %s", forbidden)
	}
	assert.Contains(t, text, `"pending"`)
	assert.Contains(t, text, "https://example.com/a")
	assert.NotContains(t, text, "https://example.com/b") // completed task omitted
}

// TestLoad_LegacyFile_IgnoresUnknownFieldsAndSkipsCompleted verifies a legacy
// state.json carrying dropped fields, speed_limit_mbps, and a completed task
// loads cleanly (Go's decoder ignores unknown fields) and skips the completed one.
func TestLoad_LegacyFile_IgnoresUnknownFieldsAndSkipsCompleted(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "state"), 0o755))
	legacy := `{
  "queue": [
    {"id":"a","url":"https://example.com/a","status":"downloading","retries":2,"size":500,"total_size":1000,"duration_ms":123,"speed_mbps":4.2,"error":"","filename":"partial-a","speed_limit_mbps":10.0},
    {"id":"b","url":"https://example.com/b","status":"completed"}
  ],
  "speed_limit_mbps": 10.0
}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "state", "state.json"), []byte(legacy), 0o644))

	repo := NewJSONRepository(dir)
	require.NoError(t, repo.Load())

	status := repo.GetStatus()
	require.Len(t, status, 1) // completed task skipped
	a := status[0]
	assert.Equal(t, domain.StatusDownloading, a.Status)
	assert.Equal(t, "https://example.com/a", a.URL)
	assert.Equal(t, "partial-a", a.Filename)
	assert.Equal(t, int64(0), a.Size) // dropped fields not restored
	assert.Equal(t, int64(0), a.TotalSize)
}

// TestLoad_MissingFile_NoOp verifies Load on an empty dir adds no tasks and errors.
func TestLoad_MissingFile_NoOp(t *testing.T) {
	repo := NewJSONRepository(t.TempDir())
	require.NoError(t, repo.Load())
	assert.Empty(t, repo.GetStatus())
}

// TestLoad_CorruptFile_QuarantinesAndStartsEmpty verifies a corrupt state file
// is moved to state.json.corrupt — so the next Save cannot overwrite the only
// copy — and the repository starts empty with a working fresh Save.
func TestLoad_CorruptFile_QuarantinesAndStartsEmpty(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "state"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "state", "state.json"), []byte("{corrupt"), 0o644))

	repo := NewJSONRepository(dir)
	err := repo.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corrupt")
	assert.Empty(t, repo.GetStatus())

	// The corrupt file was moved aside, not left in place to be clobbered.
	_, statErr := os.Stat(filepath.Join(dir, "state", "state.json"))
	assert.True(t, os.IsNotExist(statErr))
	backup, readErr := os.ReadFile(filepath.Join(dir, "state", "state.json.corrupt"))
	require.NoError(t, readErr)
	assert.Equal(t, "{corrupt", string(backup))

	// A fresh save writes a new, valid state file.
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	require.NoError(t, repo.Save())
	data, readErr := os.ReadFile(filepath.Join(dir, "state", "state.json"))
	require.NoError(t, readErr)
	assert.Contains(t, string(data), "https://example.com/a")
}

// TestSave_AtomicNoTempLeftovers verifies Save leaves no temp files behind.
func TestSave_AtomicNoTempLeftovers(t *testing.T) {
	dir := t.TempDir()
	repo := NewJSONRepository(dir)
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	require.NoError(t, repo.Save())
	require.NoError(t, repo.Save()) // overwrite in place

	entries, err := os.ReadDir(filepath.Join(dir, "state"))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "state.json", entries[0].Name())
}

// TestAdd_DuplicateURL verifies an active duplicate URL is rejected.
func TestAdd_DuplicateURL(t *testing.T) {
	repo := NewJSONRepository(t.TempDir())
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	err := repo.Add(task("a2", "https://example.com/a"))
	require.ErrorIs(t, err, domain.ErrDuplicate)
}

// TestGetStatus_ReturnsCopies verifies mutation of a returned copy does not leak in.
func TestGetStatus_ReturnsCopies(t *testing.T) {
	repo := NewJSONRepository(t.TempDir())
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	got := repo.GetStatus()
	got[0].Status = domain.StatusFailed
	assert.Equal(t, domain.StatusPending, repo.GetTask("a").Status)
}

// TestPause_Resume_Transitions verifies the repository enforces transitions.
func TestPause_Resume_Transitions(t *testing.T) {
	repo := NewJSONRepository(t.TempDir())
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	repo.SetStatus("a", domain.StatusDownloading, "")
	require.NoError(t, repo.Pause("a"))
	assert.Equal(t, domain.StatusPaused, repo.GetTask("a").Status)

	require.NoError(t, repo.Resume("a"))
	assert.Equal(t, domain.StatusPending, repo.GetTask("a").Status)
}

// TestResume_FailedResets verifies resuming a failed task clears retries and error.
func TestResume_FailedResets(t *testing.T) {
	repo := NewJSONRepository(t.TempDir())
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	repo.SetStatus("a", domain.StatusFailed, "boom")
	repo.SetRetries("a", 3)
	require.NoError(t, repo.Resume("a"))

	got := repo.GetTask("a")
	assert.Equal(t, domain.StatusPending, got.Status)
	assert.Equal(t, 0, got.Retries)
	assert.Empty(t, got.Error)
}

// TestPause_NotDownloading_ReturnsError verifies pausing a pending task errors.
func TestPause_NotDownloading_ReturnsError(t *testing.T) {
	repo := NewJSONRepository(t.TempDir())
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	require.ErrorIs(t, repo.Pause("a"), domain.ErrInvalidState)
}

// TestCancel_NotFound_ReturnsError verifies cancelling a missing task errors.
func TestCancel_NotFound_ReturnsError(t *testing.T) {
	repo := NewJSONRepository(t.TempDir())
	require.ErrorIs(t, repo.Cancel("nope"), domain.ErrNotFound)
}

// TestCancel_DeletesPartialFile verifies cancel removes the partial file.
func TestCancel_DeletesPartialFile(t *testing.T) {
	dir := t.TempDir()
	repo := NewJSONRepository(dir)
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	repo.SetFilename("a", "file.bin")
	partial := filepath.Join(dir, "file.bin")
	require.NoError(t, os.WriteFile(partial, []byte("partial"), 0o644))

	require.NoError(t, repo.Cancel("a"))
	assert.Nil(t, repo.GetTask("a"))
	_, statErr := os.Stat(partial)
	assert.True(t, os.IsNotExist(statErr))
}

// TestSetProgress verifies progress fields are written in place.
func TestSetProgress(t *testing.T) {
	repo := NewJSONRepository(t.TempDir())
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	repo.SetProgress("a", 500, 2000, 2.5, 1234)
	got := repo.GetTask("a")
	assert.Equal(t, int64(500), got.Size)
	assert.Equal(t, int64(2000), got.TotalSize)
	assert.Equal(t, 2.5, got.Speed)
	assert.Equal(t, int64(1234), got.Duration)
}
