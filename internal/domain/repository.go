package domain

// TaskRepository is the port for owning and persisting the task list.
// Implemented in infrastructure (JSON repository). All methods are safe for
// concurrent use by the application service.
type TaskRepository interface {
	// Add inserts a new task. The repository enforces dedupe.
	Add(task *DownloadTask) error
	// GetStatus returns deep copies of all tasks, ordered as stored.
	GetStatus() []*DownloadTask
	// GetTask returns a deep copy of a single task by ID, or nil if absent.
	GetTask(id string) *DownloadTask
	// SetProgress updates the downloaded/total byte counts, live speed (MB/s),
	// and elapsed duration (ms) in place.
	SetProgress(id string, size, totalSize int64, speedMBPS float64, durationMS int64)
	// SetRetries updates the retry count in place.
	SetRetries(id string, retries int)
	// SetStatus updates the status (and optional error message) in place.
	SetStatus(id string, status Status, errMsg string)
	// SetFilename records the resolved on-disk filename in place.
	SetFilename(id, filename string)
	// Pause moves a downloading task to paused.
	Pause(id string) error
	// Resume moves a paused/failed task back to pending.
	Resume(id string) error
	// Cancel removes the task and deletes any partial file on disk.
	Cancel(id string) error
	// Save persists the current task list to disk.
	Save() error
	// Load restores the task list from disk (no-op if no file exists).
	Load() error
}
