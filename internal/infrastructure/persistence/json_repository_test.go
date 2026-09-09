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
func TestSaveLoad_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	repo := NewJSONRepository(dir)
	require.NoError(t, repo.Add(task("a", "https://example.com/a")))
	require.NoError(t, repo.Add(task("b", "https://example.com/b")))
	repo.SetProgress("a", 100, 1000)
	repo.SetStatus("b", domain.StatusCompleted, "")
	require.NoError(t, repo.Save())

	loaded := NewJSONRepository(dir)
	require.NoError(t, loaded.Load())

	status := loaded.GetStatus()
	require.Len(t, status, 2)
	byID := map[string]*domain.DownloadTask{}
	for _, ts := range status {
		byID[ts.ID] = ts
	}
	assert.Equal(t, int64(100), byID["a"].Size)
	assert.Equal(t, int64(1000), byID["a"].TotalSize)
	assert.Equal(t, domain.StatusCompleted, byID["b"].Status)
}

// TestLoad_MissingFile_NoOp verifies Load on an empty dir adds no tasks and errors.
func TestLoad_MissingFile_NoOp(t *testing.T) {
	repo := NewJSONRepository(t.TempDir())
	require.NoError(t, repo.Load())
	assert.Empty(t, repo.GetStatus())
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
	repo.SetProgress("a", 500, 2000)
	got := repo.GetTask("a")
	assert.Equal(t, int64(500), got.Size)
	assert.Equal(t, int64(2000), got.TotalSize)
}
