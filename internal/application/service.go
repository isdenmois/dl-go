// Package application holds the orchestration layer: DownloadService drives the
// download lifecycle (enqueue, pause/resume/cancel, retry/backoff, throttling)
// by composing the domain ports. It depends only on domain.
package application

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"dl-go/internal/domain"
)

const (
	// channelCapacity is the bounded size of the in-flight task channel.
	channelCapacity = 1000
	// UnlimitedSpeedMBPS is the sentinel for "no throttle": any non-positive
	// speed limit normalizes to it and the engine disables rate limiting.
	UnlimitedSpeedMBPS = -1.0
	// maxSpeedMBPS is the upper clamp for a speed limit.
	maxSpeedMBPS = 1000.0
)

// DownloadService orchestrates downloads through the repository and engine
// ports. It owns the consume loop, per-task cancellation, and the retry state
// machine. All task-state mutations go through the repository (under its lock)
// so they never race the presentation read path or the state-save ticker.
type DownloadService struct {
	repo       domain.TaskRepository
	engine     domain.DownloadEngine
	maxRetries int
	retryBase  time.Duration

	ch     chan *domain.DownloadTask
	mu     sync.Mutex
	ctxs   map[string]context.CancelFunc
	queued map[string]struct{} // task IDs sitting in the channel or being processed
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
		queued:     make(map[string]struct{}),
	}
}

// Run starts the consume loop and blocks until ctx is cancelled. Callers run it
// in a goroutine.
func (s *DownloadService) Run(ctx context.Context) {
	// Restore tasks active at startup (pending, downloading, paused) so a restart
	// resumes them from their partial files via HTTP Range instead of leaving them
	// paused until a user clicks Resume. Completed and failed tasks are terminal
	// and left untouched. queue() dedupes against a concurrent Enqueue that adds
	// the same task, so it is never processed twice.
	for _, t := range s.repo.GetStatus() {
		if !t.IsTerminal() {
			s.queue(t)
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
	task.ID = newID()
	if err := s.repo.Add(task); err != nil {
		return err // ErrDuplicate
	}

	s.mu.Lock()
	if _, dup := s.queued[task.ID]; dup {
		// The startup restore already queued this task; it will be processed.
		s.mu.Unlock()
		return nil
	}
	s.queued[task.ID] = struct{}{}
	s.mu.Unlock()

	select {
	case s.ch <- task:
		return nil
	case <-ctx.Done():
		// Roll back the just-added task so it is not left pending forever.
		s.unqueue(task.ID)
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
	// ID and URL is a valid handle to push. If the previous iteration is still
	// winding down, the queue dedupe may drop this push; the winding-down
	// iteration re-queues the task on exit while it is pending.
	if task := s.repo.GetTask(id); task != nil {
		s.queue(task)
	}
	return nil
}

// Cancel removes a task and any partial file. Returns domain.ErrNotFound.
func (s *DownloadService) Cancel(id string) error {
	s.cancelTask(id)
	return s.repo.Cancel(id)
}

// SetSpeed applies mbps to the engine throttle and returns the effective limit:
// non-positive values mean unlimited (normalized to UnlimitedSpeedMBPS) and
// values above maxSpeedMBPS are clamped.
func (s *DownloadService) SetSpeed(mbps float64) float64 {
	if mbps <= 0 {
		mbps = UnlimitedSpeedMBPS
	} else if mbps > maxSpeedMBPS {
		mbps = maxSpeedMBPS
	}
	s.engine.SetRateLimit(int64(mbps * 1024 * 1024))
	return mbps
}

// SetRetryPolicy updates the retry policy (negatives clamp to zero). Changes
// apply to tasks the loop starts from now on; an in-flight retry sequence
// keeps the policy it snapshotted.
func (s *DownloadService) SetRetryPolicy(maxRetries int, retryBase time.Duration) {
	if maxRetries < 0 {
		maxRetries = 0
	}
	if retryBase < 0 {
		retryBase = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maxRetries = maxRetries
	s.retryBase = retryBase
}

// retryPolicy returns the current retry settings.
func (s *DownloadService) retryPolicy() (int, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maxRetries, s.retryBase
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
		s.unqueue(task.ID)
		// A Resume that landed while this iteration was winding down may have
		// been dropped by the queue dedupe; re-push the task if it is pending.
		s.requeueIfPending(task.ID)
	}()

	// The task may have been cancelled while it sat in the channel; the repo is
	// the source of truth, so never download a task that no longer exists.
	if s.repo.GetTask(task.ID) == nil {
		return
	}

	maxRetries, retryBase := s.retryPolicy()
	s.repo.SetStatus(task.ID, domain.StatusDownloading, "")

	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			delay := retryBase * time.Duration(1<<(attempt-1))
			select {
			case <-time.After(delay):
			case <-taskCtx.Done():
				s.markPaused(task.ID)
				return
			}
		}
		if taskCtx.Err() != nil {
			s.markPaused(task.ID)
			return
		}
		err := s.engine.Download(taskCtx, task)
		if taskCtx.Err() != nil {
			s.markPaused(task.ID)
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
		fmt.Sprintf("failed after %d retries: %v", maxRetries, lastErr))
}

// markPaused pauses a task only while it is still downloading. If a newer user
// action (Resume, Cancel) already moved the task elsewhere, the guarded
// transition fails and the newer state wins instead of being clobbered.
func (s *DownloadService) markPaused(id string) {
	_ = s.repo.Pause(id) // ErrInvalidState / ErrNotFound: a newer action won
}

// queue sends a task handle for processing unless its ID is already queued or
// being processed. The startup restore and Enqueue can race on the same task;
// deduping by ID guarantees it is processed exactly once. Returns false when
// the task was dropped as a duplicate or the channel is full.
func (s *DownloadService) queue(task *domain.DownloadTask) bool {
	s.mu.Lock()
	if _, ok := s.queued[task.ID]; ok {
		s.mu.Unlock()
		return false
	}
	s.queued[task.ID] = struct{}{}
	s.mu.Unlock()

	select {
	case s.ch <- task:
		return true
	default:
		s.unqueue(task.ID)
		return false
	}
}

func (s *DownloadService) unqueue(id string) {
	s.mu.Lock()
	delete(s.queued, id)
	s.mu.Unlock()
}

// requeueIfPending pushes a fresh copy of the task when it is still pending —
// e.g. a Resume that raced the winding-down of the previous iteration.
func (s *DownloadService) requeueIfPending(id string) {
	if t := s.repo.GetTask(id); t != nil && t.Status == domain.StatusPending {
		s.queue(t)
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

// newID returns a UUIDv7 (RFC 9562) task ID: the leading 48 bits are a Unix
// millisecond timestamp, so IDs sort by creation time, and the remaining bits
// are random (collisions are negligible in practice).
func newID() string {
	id, err := uuid.NewV7()
	if err != nil {
		// Randomness failure is effectively impossible; fall back to a v4
		// random UUID, which is still unique.
		return uuid.NewString()
	}
	return id.String()
}
