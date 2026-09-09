// Package application holds the orchestration layer: DownloadService drives the
// download lifecycle (enqueue, pause/resume/cancel, retry/backoff, throttling)
// by composing the domain ports. It depends only on domain.
package application

import (
	"context"
	"crypto/rand"
	"fmt"
	"sync"
	"time"

	"dl-go/internal/domain"
)

// channelCapacity is the bounded size of the in-flight task channel.
const channelCapacity = 1000

// DownloadService orchestrates downloads through the repository and engine
// ports. It owns the consume loop, per-task cancellation, and the retry state
// machine. All task-state mutations go through the repository (under its lock)
// so they never race the presentation read path or the state-save ticker.
type DownloadService struct {
	repo       domain.TaskRepository
	engine     domain.DownloadEngine
	maxRetries int
	retryBase  time.Duration

	ch   chan *domain.DownloadTask
	mu   sync.Mutex
	ctxs map[string]context.CancelFunc
}

// NewDownloadService builds a service. retryBase is the base backoff delay; the
// delay for attempt N is retryBase * 2^(N-1).
func NewDownloadService(repo domain.TaskRepository, engine domain.DownloadEngine, maxRetries int, retryBase time.Duration) *DownloadService {
	return &DownloadService{
		repo:       repo,
		engine:     engine,
		maxRetries: maxRetries,
		retryBase:  retryBase,
		ch:         make(chan *domain.DownloadTask, channelCapacity),
		ctxs:       make(map[string]context.CancelFunc),
	}
}

// Run starts the consume loop and blocks until ctx is cancelled. Callers run it
// in a goroutine.
func (s *DownloadService) Run(ctx context.Context) {
	// Restore tasks active at startup (pending, downloading, paused) so a restart
	// resumes them from their partial files via HTTP Range instead of leaving them
	// paused until a user clicks Resume. Completed and failed tasks are terminal
	// and left untouched.
	for _, t := range s.repo.GetStatus() {
		if !t.IsTerminal() {
			s.push(t)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case task, ok := <-s.ch:
			if !ok {
				return
			}
			s.loop(ctx, task)
		}
	}
}

// Enqueue validates the URL, dedupes against the queue, stores the task, and
// queues it for processing. Returns domain.ErrEmptyURL or domain.ErrDuplicate.
func (s *DownloadService) Enqueue(ctx context.Context, url string) error {
	task, err := domain.NewTask(url)
	if err != nil {
		return err
	}
	task.ID = s.nextID()
	if err := s.repo.Add(task); err != nil {
		return err // ErrDuplicate
	}

	select {
	case s.ch <- task:
		return nil
	case <-ctx.Done():
		// Roll back the just-added task so it is not left pending forever.
		_ = s.repo.Cancel(task.ID)
		return ctx.Err()
	}
}

// Status returns deep copies of all tasks.
func (s *DownloadService) Status() []*domain.DownloadTask {
	return s.repo.GetStatus()
}

// Pause moves a downloading task to paused and aborts its in-flight transfer.
// Returns domain.ErrNotFound or domain.ErrInvalidState.
func (s *DownloadService) Pause(id string) error {
	if err := s.repo.Pause(id); err != nil {
		return err
	}
	s.cancelTask(id)
	return nil
}

// Resume returns a paused/failed task to pending and queues it again. Returns
// domain.ErrNotFound or domain.ErrInvalidState.
func (s *DownloadService) Resume(id string) error {
	if err := s.repo.Resume(id); err != nil {
		return err
	}
	// The engine and loop address the task by ID, so a copy carrying the same
	// ID and URL is a valid handle to push.
	if task := s.repo.GetTask(id); task != nil {
		s.push(task)
	}
	return nil
}

// Cancel removes a task and any partial file. Returns domain.ErrNotFound.
func (s *DownloadService) Cancel(id string) error {
	s.cancelTask(id)
	return s.repo.Cancel(id)
}

// SetSpeed clamps mbps to [0,1000] and applies it to the engine throttle.
func (s *DownloadService) SetSpeed(mbps float64) {
	if mbps < 0 {
		mbps = 0
	}
	if mbps > 1000 {
		mbps = 1000
	}
	s.engine.SetRateLimit(int64(mbps * 1024 * 1024))
}

// Save persists the task list.
func (s *DownloadService) Save() error {
	return s.repo.Save()
}

// loop runs one task through the retry/backoff state machine until it completes,
// fails, or is paused via cancellation.
func (s *DownloadService) loop(ctx context.Context, task *domain.DownloadTask) {
	taskCtx, cancel := context.WithCancel(ctx)
	s.setCancel(task.ID, cancel)
	defer func() {
		cancel()
		s.deleteCancel(task.ID)
	}()

	s.repo.SetStatus(task.ID, domain.StatusDownloading, "")

	var lastErr error
	for attempt := 0; attempt <= s.maxRetries; attempt++ {
		if attempt > 0 {
			delay := s.retryBase * time.Duration(1<<(attempt-1))
			select {
			case <-time.After(delay):
			case <-taskCtx.Done():
				s.repo.SetStatus(task.ID, domain.StatusPaused, "")
				return
			}
		}
		if taskCtx.Err() != nil {
			s.repo.SetStatus(task.ID, domain.StatusPaused, "")
			return
		}
		err := s.engine.Download(taskCtx, task)
		if taskCtx.Err() != nil {
			s.repo.SetStatus(task.ID, domain.StatusPaused, "")
			return
		}
		if err == nil {
			s.repo.SetRetries(task.ID, 0)
			s.repo.SetStatus(task.ID, domain.StatusCompleted, "")
			return
		}
		lastErr = err
		s.repo.SetRetries(task.ID, attempt+1)
	}
	s.repo.SetStatus(task.ID, domain.StatusFailed,
		fmt.Sprintf("failed after %d retries: %v", s.maxRetries, lastErr))
}

// push queues a task handle for processing (best-effort; never blocks).
func (s *DownloadService) push(task *domain.DownloadTask) {
	select {
	case s.ch <- task:
	default:
		// Channel full (back pressure). The task remains in the repository as
		// pending and is picked up once space frees.
	}
}

func (s *DownloadService) setCancel(id string, cancel context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ctxs[id] = cancel
}

func (s *DownloadService) deleteCancel(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.ctxs, id)
}

func (s *DownloadService) cancelTask(id string) {
	s.mu.Lock()
	cancel := s.ctxs[id]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// nextID generates a short, collision-checked ID against the current queue.
func (s *DownloadService) nextID() string {
	used := make(map[string]struct{}, len(s.repo.GetStatus()))
	for _, t := range s.repo.GetStatus() {
		used[t.ID] = struct{}{}
	}
	for i := 0; ; i++ {
		var buf [6]byte
		if _, err := rand.Read(buf[:]); err != nil {
			return fmt.Sprintf("%012x", uint64(i))
		}
		id := fmt.Sprintf("%x%04x", buf, uint16(i))
		if _, ok := used[id]; !ok {
			return id
		}
	}
}
