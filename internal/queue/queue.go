package queue

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DownloadTask represents a single download task
type DownloadTask struct {
	ID        string        `json:"id"`
	URL       string        `json:"url"`
	Status    string        `json:"status"`
	Retries   int           `json:"retries"`
	Size      int64         `json:"size"`
	Duration  time.Duration `json:"duration"`
	Speed     float64       `json:"speed"`
	Error     string        `json:"error,omitempty"`
	Filename  string        `json:"filename,omitempty"`
	TotalSize int64         `json:"total_size,omitempty"`
}

// Status constants
const (
	StatusPending     = "pending"
	StatusDownloading = "downloading"
	StatusCompleted   = "completed"
	StatusFailed      = "failed"
	StatusPaused      = "paused"
)

// Queue manages download tasks
type Queue struct {
	tasks []*DownloadTask
	ch    chan *DownloadTask
	mu    sync.RWMutex

	dataDir     string
	speedLimit  float64
	maxRetries  int
	retryBaseMS int
}

// New creates a new Queue
func New(dataDir string, speedLimit float64, maxRetries int, retryBaseMS int) *Queue {
	return &Queue{
		tasks:       make([]*DownloadTask, 0),
		ch:          make(chan *DownloadTask, 1000),
		dataDir:     dataDir,
		speedLimit:  speedLimit,
		maxRetries:  maxRetries,
		retryBaseMS: retryBaseMS,
	}
}

// Add validates and adds a URL to the queue
func (q *Queue) Add(url string) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	// Validate URL
	if url == "" {
		return fmt.Errorf("empty URL")
	}

	// Check duplicates
	for _, t := range q.tasks {
		if t.URL == url && t.Status != StatusCompleted && t.Status != StatusFailed {
			return fmt.Errorf("duplicate URL in queue: %s", url)
		}
	}

	// Create task
	task := &DownloadTask{
		ID:       generateID(url),
		URL:      url,
		Status:   StatusPending,
		Retries:  0,
		Size:     0,
		Duration: 0,
		Speed:    0,
	}

	q.tasks = append(q.tasks, task)
	q.ch <- task

	return nil
}

// GetStatus returns a copy of all tasks for API
func (q *Queue) GetStatus() []*DownloadTask {
	q.mu.RLock()
	defer q.mu.RUnlock()

	result := make([]*DownloadTask, len(q.tasks))
	for i, t := range q.tasks {
		// Return copy to prevent mutation
		copy := *t
		result[i] = &copy
	}
	return result
}

// SetSpeed updates the global speed limit
func (q *Queue) SetSpeed(mbps float64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.speedLimit = mbps
}

// GetSpeed returns current speed limit
func (q *Queue) GetSpeed() float64 {
	q.mu.RLock()
	defer q.mu.RUnlock()
	return q.speedLimit
}

// Chan returns the task channel for the downloader
func (q *Queue) Chan() chan *DownloadTask {
	return q.ch
}

// Pause pauses a specific task
func (q *Queue) Pause(taskID string) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	for _, t := range q.tasks {
		if t.ID == taskID {
			if t.Status == StatusDownloading {
				t.Status = StatusPaused
				return nil
			}
			return fmt.Errorf("task not downloading: %s", t.Status)
		}
	}
	return fmt.Errorf("task not found: %s", taskID)
}

// Resume resumes a paused task
func (q *Queue) Resume(taskID string) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	for _, t := range q.tasks {
		if t.ID == taskID {
			if t.Status == StatusPaused {
				t.Status = StatusPending
				q.ch <- t
				return nil
			}
			if t.Status == StatusFailed {
				t.Status = StatusPending
				t.Retries = 0
				t.Error = ""
				q.ch <- t
				return nil
			}
			return fmt.Errorf("task not paused or failed: %s", t.Status)
		}
	}
	return fmt.Errorf("task not found: %s", taskID)
}

// Cancel removes a task from the queue and deletes partial file
func (q *Queue) Cancel(taskID string) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	for i, t := range q.tasks {
		if t.ID == taskID {
			// Delete partial file if exists
			if t.Filename != "" {
				filePath := filepath.Join(q.dataDir, t.Filename)
				if _, err := os.Stat(filePath); err == nil {
					os.Remove(filePath)
				}
			}

			// Remove from tasks slice
			q.tasks = append(q.tasks[:i], q.tasks[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("task not found: %s", taskID)
}

// GetTask returns a specific task by ID
func (q *Queue) GetTask(taskID string) *DownloadTask {
	q.mu.RLock()
	defer q.mu.RUnlock()

	for _, t := range q.tasks {
		if t.ID == taskID {
			return t
		}
	}
	return nil
}

// UpdateTask updates task fields (for progress updates)
func (q *Queue) UpdateTask(taskID string, updates map[string]interface{}) {
	q.mu.Lock()
	defer q.mu.Unlock()

	for _, t := range q.tasks {
		if t.ID == taskID {
			if v, ok := updates["status"].(string); ok {
				t.Status = v
			}
			if v, ok := updates["size"].(int64); ok {
				t.Size = v
			}
			if v, ok := updates["speed"].(float64); ok {
				t.Speed = v
			}
			if v, ok := updates["duration"].(time.Duration); ok {
				t.Duration = v
			}
			if v, ok := updates["error"].(string); ok {
				t.Error = v
			}
			if v, ok := updates["filename"].(string); ok {
				t.Filename = v
			}
			if v, ok := updates["retries"].(int); ok {
				t.Retries = v
			}
			if v, ok := updates["total_size"].(int64); ok {
				t.TotalSize = v
			}
			return
		}
	}
}

// Save persists queue state to disk
func (q *Queue) Save() error {
	q.mu.RLock()
	defer q.mu.RUnlock()

	data, err := json.MarshalIndent(q, "", "  ")
	if err != nil {
		return err
	}

	stateDir := filepath.Join(q.dataDir, "state")
	os.MkdirAll(stateDir, 0755)

	statePath := filepath.Join(stateDir, "state.json")
	return os.WriteFile(statePath, data, 0644)
}

// Load restores queue state from disk
func (q *Queue) Load() error {
	statePath := filepath.Join(q.dataDir, "state", "state.json")

	data, err := os.ReadFile(statePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // No state to load
		}
		return err
	}

	var state struct {
		Queue          []*DownloadTask `json:"queue"`
		SpeedLimitMBPS float64         `json:"speed_limit_mbps"`
	}

	if err := json.Unmarshal(data, &state); err != nil {
		return err
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	q.tasks = state.Queue
	if state.SpeedLimitMBPS > 0 {
		q.speedLimit = state.SpeedLimitMBPS
	}

	// Re-populate channel with pending tasks
	for _, t := range q.tasks {
		if t.Status == StatusPending {
			q.ch <- t
		}
	}

	return nil
}

// generateID creates a task ID from URL
func generateID(url string) string {
	// Use URL as ID (simple, human-readable)
	return url
}
