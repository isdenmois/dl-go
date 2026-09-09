// Package domain holds the innermost, dependency-free model of dl-go: the
// DownloadTask entity, its state machine, and the ports (TaskRepository,
// DownloadEngine) that outer layers must implement. Nothing in this package
// imports anything under dl-go/internal/*.
package domain

import "fmt"

// Status is the lifecycle state of a download. The string values are
// load-bearing: the web UI and REST API render and filter on them, and the
// persisted state.json stores them verbatim.
type Status string

const (
	StatusPending     Status = "pending"
	StatusDownloading Status = "downloading"
	StatusCompleted   Status = "completed"
	StatusFailed      Status = "failed"
	StatusPaused      Status = "paused"
)

// Sentinel errors. Kept as package-level sentinels so the presentation layer
// can map them to specific HTTP status codes and the application layer can
// compare with errors.Is.
var (
	ErrEmptyURL     = fmt.Errorf("empty URL")
	ErrDuplicate    = fmt.Errorf("duplicate URL in queue")
	ErrNotFound     = fmt.Errorf("task not found")
	ErrInvalidState = fmt.Errorf("invalid state transition")
)

// DownloadTask is the domain entity. It is also the API/state model: the same
// struct serializes directly to REST responses and to state.json (no DTO
// layer). duration_ms and speed_mbps use friendly units (milliseconds, MB/s).
type DownloadTask struct {
	ID        string  `json:"id"`
	URL       string  `json:"url"`
	Status    Status  `json:"status"`
	Retries   int     `json:"retries"`
	Size      int64   `json:"size"`
	Duration  int64   `json:"duration_ms"`
	Speed     float64 `json:"speed_mbps"`
	Error     string  `json:"error,omitempty"`
	Filename  string  `json:"filename,omitempty"`
	TotalSize int64   `json:"total_size"`
}

// NewTask builds a pending task from a URL, validating that the URL is
// non-empty. The caller is responsible for dedupe checks against the
// repository.
func NewTask(url string) (*DownloadTask, error) {
	task := &DownloadTask{URL: url, Status: StatusPending}
	if err := task.Validate(); err != nil {
		return nil, err
	}
	return task, nil
}

// Validate rejects a task with an empty URL.
func (t *DownloadTask) Validate() error {
	if t.URL == "" {
		return ErrEmptyURL
	}
	return nil
}

// allowedTransitions maps each source status to the set of statuses it may move
// to. Anything not listed is an invalid transition.
var allowedTransitions = map[Status]map[Status]bool{
	StatusPending: {StatusDownloading: true},
	StatusDownloading: {
		StatusPaused:    true,
		StatusCompleted: true,
		StatusFailed:    true,
	},
	StatusPaused: {StatusPending: true},
	StatusFailed: {StatusPending: true},
}

// TransitionTo enforces the download state machine. It returns ErrInvalidState
// for any transition not explicitly allowed.
func (t *DownloadTask) TransitionTo(status Status) error {
	allowed, ok := allowedTransitions[t.Status]
	if !ok || !allowed[status] {
		return ErrInvalidState
	}
	t.Status = status
	return nil
}

// IsTerminal reports whether the task has reached a final state.
func (t *DownloadTask) IsTerminal() bool {
	return t.Status == StatusCompleted || t.Status == StatusFailed
}
