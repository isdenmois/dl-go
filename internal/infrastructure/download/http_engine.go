// Package download implements the domain.DownloadEngine port: a single throttled
// HTTP transfer with Range-based resume. It depends only on the domain package
// (plus the TaskRepository port, used to publish progress under a lock so it
// never races the API's read path or the state-save ticker).
package download

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

	"dl-go/internal/domain"
)

const (
	chunkSize       = 16 * 1024
	defaultBytesSec = 10 * 1024 * 1024 // 10 MB/s throttle applied before config is loaded
	progressEvery   = 500 * time.Millisecond
)

// HTTPEngine performs one HTTP download of a task to <dataDir>/<filename>.
type HTTPEngine struct {
	dataDir string
	// limiter is the shared throttle, or nil when unlimited. It is swapped
	// atomically because SetRateLimit runs on an API goroutine while downloads
	// read it concurrently.
	limiter atomic.Pointer[rate.Limiter]
	repo    domain.TaskRepository
}

// Ensure HTTPEngine satisfies the port at compile time.
var _ domain.DownloadEngine = (*HTTPEngine)(nil)

// NewHTTPEngine creates an engine rooted at dataDir. It takes the repository so
// progress updates go through its lock (see the package doc). It starts with
// the default throttle until the loaded config is applied via SetRateLimit.
func NewHTTPEngine(dataDir string, repo domain.TaskRepository) *HTTPEngine {
	e := &HTTPEngine{
		dataDir: dataDir,
		repo:    repo,
	}
	e.limiter.Store(newLimiter(defaultBytesSec))
	return e
}

// SetRateLimit recreates the throttle. bytesPerSec <= 0 means unlimited: the
// limiter is dropped and transfers run unthrottled.
func (e *HTTPEngine) SetRateLimit(bytesPerSec int64) {
	if bytesPerSec <= 0 {
		e.limiter.Store(nil)
		return
	}
	e.limiter.Store(newLimiter(bytesPerSec))
}

// newLimiter builds a token bucket refilling at bytesPerSec with one second of
// burst capacity.
func newLimiter(bytesPerSec int64) *rate.Limiter {
	return rate.NewLimiter(rate.Every(time.Second/time.Duration(bytesPerSec)), int(bytesPerSec))
}

// Download performs one transfer of task.URL to task.Filename with Range resume.
// It does not retry; the application service owns the retry/backoff state
// machine. It returns nil on success or a wrapped error on failure. Context
// cancellation surfaces as a normal returned error; the service maps it to
// "paused" by checking taskCtx.Err() itself. An already-cancelled context is
// rejected up front so no file is created and no connection is opened.
func (e *HTTPEngine) Download(ctx context.Context, task *domain.DownloadTask) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}

	filename := resolveFilename(task.URL)
	e.repo.SetFilename(task.ID, filename)
	filePath := filepath.Join(e.dataDir, filename)

	// Resume from an existing partial file, if any.
	var existingSize int64
	if info, err := os.Stat(filePath); err == nil {
		existingSize = info.Size()
	}

	file, err := openDownloadFile(filePath, existingSize)
	if err != nil {
		return fmt.Errorf("open file: %w", err)
	}
	defer file.Close()

	client := &http.Client{
		Transport: &http.Transport{ResponseHeaderTimeout: 30 * time.Second},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, task.URL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	if existingSize > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existingSize))
	}

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return context.Canceled
		}
		return fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	// Handle resume-specific responses. existingSize == 0 never enters here.
	if existingSize > 0 {
		switch resp.StatusCode {
		case http.StatusPartialContent:
			// continue from the partial
		case http.StatusRequestedRangeNotSatisfiable:
			// partial is actually complete: drop it and start over
			file.Close()
			_ = os.Remove(filePath)
			file, err = os.Create(filePath)
			if err != nil {
				return fmt.Errorf("recreate file: %w", err)
			}
			existingSize = 0
		default:
			// server ignores Range: start over with a fresh file
			file.Close()
			file, err = os.Create(filePath)
			if err != nil {
				return fmt.Errorf("recreate file: %w", err)
			}
			existingSize = 0
		}
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("http status: %d", resp.StatusCode)
	}

	totalSize := computeTotalSize(resp, existingSize)
	e.repo.SetProgress(task.ID, existingSize, totalSize, 0, 0)

	buf := make([]byte, chunkSize)
	startTime := time.Now()     // window start: decides when to publish
	downloadStart := time.Now() // transfer start: drives duration and speed
	var downloaded int64        // bytes read since transfer start (for speed)

	// publish records the current size plus live speed and elapsed duration.
	// Size is the session total (existing + downloaded) so it stays exact no
	// matter when the window fires; speed is the average over the whole
	// transfer, which stays correct on resume.
	publish := func() {
		elapsed := time.Since(downloadStart)
		speed := 0.0
		if elapsed > 0 {
			speed = float64(downloaded) / elapsed.Seconds() / (1024 * 1024)
		}
		e.repo.SetProgress(task.ID, existingSize+downloaded, totalSize, speed, elapsed.Milliseconds())
	}

	for {
		if ctx.Err() != nil {
			return context.Canceled
		}
		// Reload each iteration so a mid-transfer SetRateLimit applies promptly;
		// nil means unlimited.
		if lim := e.limiter.Load(); lim != nil {
			if werr := lim.WaitN(ctx, len(buf)); werr != nil {
				if ctx.Err() != nil {
					return context.Canceled
				}
				return fmt.Errorf("rate limit: %w", werr)
			}
		}

		n, rerr := io.ReadFull(resp.Body, buf)
		if ctx.Err() != nil {
			return context.Canceled
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil && rerr != io.ErrUnexpectedEOF {
			return fmt.Errorf("read: %w", rerr)
		}
		if _, werr := file.Write(buf[:n]); werr != nil {
			return fmt.Errorf("write: %w", werr)
		}
		downloaded += int64(n)

		// Publish progress every 500ms through the locked repo path so it never
		// races the API read path or the state-save ticker.
		if time.Since(startTime) >= progressEvery {
			publish()
			startTime = time.Now()
		}
	}

	publish()
	return nil
}

// openDownloadFile opens the download target: append mode for a resume, or
// create/truncate for a fresh download.
func openDownloadFile(filePath string, existingSize int64) (*os.File, error) {
	if existingSize > 0 {
		return os.OpenFile(filePath, os.O_WRONLY|os.O_APPEND, 0o644)
	}
	return os.Create(filePath)
}

// computeTotalSize derives the full file size from Content-Range (resume) or
// Content-Length (fresh), accounting for any bytes already present.
func computeTotalSize(resp *http.Response, existingSize int64) int64 {
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		var start, end, total int64
		_, _ = fmt.Sscanf(cr, "bytes %d-%d/%d", &start, &end, &total)
		return total
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		var n int64
		_, _ = fmt.Sscanf(cl, "%d", &n)
		return existingSize + n
	}
	return 0
}

// resolveFilename determines the output filename from the URL path basename,
// hashing as a fallback on parse failure or an empty path.
func resolveFilename(urlStr string) string {
	u, err := url.Parse(urlStr)
	if err != nil {
		return shaHex(urlStr)
	}
	base := filepath.Base(u.Path)
	if base == "" || base == "." || base == "/" {
		return shaHex(urlStr)
	}
	base = strings.ReplaceAll(base, " ", "_")
	base = strings.ReplaceAll(base, "\"", "")
	base = strings.ReplaceAll(base, "'", "")
	return base
}

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", sum)
}
