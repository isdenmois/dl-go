// Package persistence implements the domain.TaskRepository port using a JSON
// file on disk. It depends only on the domain package.
package persistence

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"dl-go/internal/domain"
)

// stateFile is the on-disk shape of <dataDir>/state/state.json. Only the fields
// a task needs to survive a restart are persisted; live progress and derived
// metrics are dropped so state.json stays small.
type stateFile struct {
	Queue []*persistedTask `json:"queue"`
}

// persistedTask is the on-disk shape of a single task. It carries only what
// must survive a restart and omits live progress (size/total_size), derived
// metrics (retries, duration_ms, speed_mbps), and the live speed limit.
type persistedTask struct {
	ID       string        `json:"id"`
	URL      string        `json:"url"`
	Status   domain.Status `json:"status"`
	Error    string        `json:"error,omitempty"`
	Filename string        `json:"filename,omitempty"`
}

// toPersisted projects a live task onto its on-disk shape.
func toPersisted(t *domain.DownloadTask) *persistedTask {
	return &persistedTask{
		ID:       t.ID,
		URL:      t.URL,
		Status:   t.Status,
		Error:    t.Error,
		Filename: t.Filename,
	}
}

// JSONRepository persists the task list to a JSON file. It owns the data
// directory so it can delete partial download files on Cancel. Insertion order
// is preserved via order alongside the map for deterministic GetStatus output.
type JSONRepository struct {
	mu      sync.RWMutex
	dataDir string
	tasks   map[string]*domain.DownloadTask
	order   []string
}

// Ensure JSONRepository satisfies the port at compile time.
var _ domain.TaskRepository = (*JSONRepository)(nil)

// NewJSONRepository creates a repository rooted at dataDir. Load() must be
// called to populate the task list from disk.
func NewJSONRepository(dataDir string) *JSONRepository {
	return &JSONRepository{
		dataDir: dataDir,
		tasks:   make(map[string]*domain.DownloadTask),
	}
}

// Add inserts a new task, rejecting an active duplicate URL with ErrDuplicate.
func (r *JSONRepository) Add(task *domain.DownloadTask) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.tasks {
		if t.URL == task.URL {
			return domain.ErrDuplicate
		}
	}
	r.tasks[task.ID] = task
	r.order = append(r.order, task.ID)
	return nil
}

// GetStatus returns deep copies of all tasks in insertion order.
func (r *JSONRepository) GetStatus() []*domain.DownloadTask {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*domain.DownloadTask, 0, len(r.order))
	for _, id := range r.order {
		if t, ok := r.tasks[id]; ok {
			out = append(out, copyTask(t))
		}
	}
	return out
}

// GetTask returns a deep copy of a single task by ID, or nil if absent.
func (r *JSONRepository) GetTask(id string) *domain.DownloadTask {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if t, ok := r.tasks[id]; ok {
		return copyTask(t)
	}
	return nil
}

// SetProgress updates the downloaded/total byte counts, live speed, and
// elapsed duration in place.
func (r *JSONRepository) SetProgress(id string, size, totalSize int64, speedMBPS float64, durationMS int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tasks[id]; ok {
		t.Size = size
		t.TotalSize = totalSize
		t.Speed = speedMBPS
		t.Duration = durationMS
	}
}

// SetRetries updates the retry count in place.
func (r *JSONRepository) SetRetries(id string, retries int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tasks[id]; ok {
		t.Retries = retries
	}
}

// SetStatus updates the status (and optional error message) in place.
func (r *JSONRepository) SetStatus(id string, status domain.Status, errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tasks[id]; ok {
		t.Status = status
		t.Error = errMsg
	}
}

// SetFilename records the resolved on-disk filename in place.
func (r *JSONRepository) SetFilename(id, filename string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tasks[id]; ok {
		t.Filename = filename
	}
}

// Pause moves a downloading task to paused; ErrNotFound if absent,
// ErrInvalidState if not downloading.
func (r *JSONRepository) Pause(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tasks[id]
	if !ok {
		return domain.ErrNotFound
	}
	return t.TransitionTo(domain.StatusPaused)
}

// Resume moves a paused/failed task back to pending, clearing retries and error
// when it was failed. ErrNotFound if absent, ErrInvalidState otherwise.
func (r *JSONRepository) Resume(id string) error {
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

// Cancel removes the task and deletes any partial file at <dataDir>/<filename>.
// ErrNotFound if absent.
func (r *JSONRepository) Cancel(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tasks[id]
	if !ok {
		return domain.ErrNotFound
	}
	if t.Filename != "" {
		_ = os.Remove(filepath.Join(r.dataDir, t.Filename))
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

// Save persists the task list to <dataDir>/state/state.json. Completed tasks
// are omitted; live progress and derived metrics are dropped via persistedTask.
// The write is atomic (temp file + rename) so a crash mid-write cannot corrupt
// the state file, and the disk I/O happens outside the repository lock so it
// never blocks the API read path.
func (r *JSONRepository) Save() error {
	r.mu.RLock()
	sf := stateFile{
		Queue: make([]*persistedTask, 0, len(r.order)),
	}
	for _, id := range r.order {
		if t, ok := r.tasks[id]; ok {
			if t.Status == domain.StatusCompleted {
				continue
			}
			sf.Queue = append(sf.Queue, toPersisted(t))
		}
	}
	data, err := json.MarshalIndent(sf, "", "  ")
	r.mu.RUnlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(r.dataDir, "state"), 0o755); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(r.dataDir, "state", "state.json"), data, 0o644)
}

// Load restores the task list from <dataDir>/state/state.json. A missing file
// is a no-op (returns nil). Unknown fields in older files are ignored. A
// corrupt file is moved aside to state.json.corrupt — so the next Save cannot
// overwrite the only copy — and the error is returned; the repository starts
// empty either way.
func (r *JSONRepository) Load() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	path := filepath.Join(r.dataDir, "state", "state.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var sf stateFile
	if err := json.Unmarshal(data, &sf); err != nil {
		r.tasks = make(map[string]*domain.DownloadTask)
		r.order = r.order[:0]
		return quarantine(path, err)
	}
	r.tasks = make(map[string]*domain.DownloadTask)
	r.order = r.order[:0]
	for _, pt := range sf.Queue {
		if pt == nil {
			continue
		}
		if pt.Status == domain.StatusCompleted {
			continue // completed tasks are never persisted; drop any legacy ones
		}
		r.tasks[pt.ID] = &domain.DownloadTask{
			ID:       pt.ID,
			URL:      pt.URL,
			Status:   pt.Status,
			Error:    pt.Error,
			Filename: pt.Filename,
		}
		r.order = append(r.order, pt.ID)
	}
	return nil
}

// quarantine moves a corrupt file aside so the recovery data survives the next
// Save, and wraps the original parse error with what happened to the file.
func quarantine(path string, err error) error {
	backup := path + ".corrupt"
	if rerr := os.Rename(path, backup); rerr != nil {
		return fmt.Errorf("state file is corrupt and could not be moved to %s: %w", backup, err)
	}
	return fmt.Errorf("state file is corrupt, moved to %s: %w", backup, err)
}

// writeFileAtomic writes data via a temp file in the same directory and renames
// it into place, so readers never observe a partial write.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op once the rename succeeded
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// copyTask returns a value copy of a task so callers cannot mutate stored state.
func copyTask(t *domain.DownloadTask) *domain.DownloadTask {
	cp := *t
	return &cp
}
