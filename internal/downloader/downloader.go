package downloader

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
	"time"

	"golang.org/x/time/rate"

	"dl-go/internal/queue"
)

// Downloader handles throttled HTTP downloads
type Downloader struct {
	queue      *queue.Queue
	limiter    *rate.Limiter
	dataDir    string
	maxRetries int
	retryBase  time.Duration
}

// New creates a new Downloader
func New(q *queue.Queue, dataDir string, speedLimit float64, maxRetries int, retryBaseMS int) *Downloader {
	// Convert MBPS to bytes/sec for rate limiter
	bytesPerSec := int64(speedLimit * 1024 * 1024)
	if bytesPerSec <= 0 {
		bytesPerSec = 10 * 1024 * 1024 // default 10 MB/s
	}

	return &Downloader{
		queue:      q,
		limiter:    rate.NewLimiter(rate.Every(time.Second/time.Duration(bytesPerSec)), int(bytesPerSec)),
		dataDir:    dataDir,
		maxRetries: maxRetries,
		retryBase:  time.Duration(retryBaseMS) * time.Millisecond,
	}
}

// Run starts the download loop
func (d *Downloader) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case task, ok := <-d.queue.Chan():
			if !ok {
				return
			}
			d.download(ctx, task)
		}
	}
}

// SetSpeed updates the rate limiter
func (d *Downloader) SetSpeed(mbps float64) {
	bytesPerSec := int64(mbps * 1024 * 1024)
	if bytesPerSec <= 0 {
		bytesPerSec = 10 * 1024 * 1024
	}
	d.limiter = rate.NewLimiter(rate.Every(time.Second/time.Duration(bytesPerSec)), int(bytesPerSec))
}

// download executes a single download task with retry logic
func (d *Downloader) download(ctx context.Context, task *queue.DownloadTask) {
	task.Status = queue.StatusDownloading
	d.queue.UpdateTask(task.ID, map[string]interface{}{"status": task.Status})

	var err error
	var lastErr error

	// Retry loop with exponential backoff
	for attempt := 0; attempt <= d.maxRetries; attempt++ {
		if attempt > 0 {
			// Exponential backoff: 2s, 4s, 8s
			delay := d.retryBase * time.Duration(1<<(attempt-1))
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				task.Status = queue.StatusPaused
				d.queue.UpdateTask(task.ID, map[string]interface{}{"status": task.Status})
				return
			}
			task.Retries = attempt
			d.queue.UpdateTask(task.ID, map[string]interface{}{"retries": attempt})
		}

		err = d.executeDownload(ctx, task)
		if err == nil {
			return // Success
		}

		lastErr = err
		task.Retries = attempt + 1
	}

	// All retries exhausted
	task.Status = queue.StatusFailed
	task.Error = fmt.Sprintf("failed after %d retries: %v", d.maxRetries, lastErr)
	d.queue.UpdateTask(task.ID, map[string]interface{}{
		"status":  task.Status,
		"error":   task.Error,
		"retries": task.Retries,
	})
}

// executeDownload performs the actual download with resume support
func (d *Downloader) executeDownload(ctx context.Context, task *queue.DownloadTask) error {
	// Resolve filename
	filename := d.resolveFilename(task.URL)
	task.Filename = filename
	d.queue.UpdateTask(task.ID, map[string]interface{}{"filename": filename})

	filePath := filepath.Join(d.dataDir, filename)

	// Check for existing partial file for resume
	var existingSize int64 = 0
	if info, err := os.Stat(filePath); err == nil {
		existingSize = info.Size()
	}

	// Prepare file
	var file *os.File
	var err error

	if existingSize > 0 {
		// Resume: open in append mode
		file, err = os.OpenFile(filePath, os.O_WRONLY|os.O_APPEND, 0644)
	} else {
		// New download
		file, err = os.Create(filePath)
	}
	if err != nil {
		return fmt.Errorf("open file: %w", err)
	}
	defer file.Close()

	// Create client with 30s response header timeout
	client := &http.Client{
		Transport: &http.Transport{
			ResponseHeaderTimeout: 30 * time.Second,
		},
	}

	// Create request
	req, err := http.NewRequestWithContext(ctx, "GET", task.URL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	// Set Range header for resume
	if existingSize > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existingSize))
	}

	// Execute request
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	// Handle resume response
	if existingSize > 0 {
		if resp.StatusCode == http.StatusPartialContent {
			// Resume from existing position
			task.Size = existingSize
		} else if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			// File is already complete, delete and start over
			file.Close()
			os.Remove(filePath)
			file, err = os.Create(filePath)
			if err != nil {
				return fmt.Errorf("recreate file: %w", err)
			}
			existingSize = 0
		} else {
			// Server doesn't support resume, start over
			file.Close()
			file, err = os.Create(filePath)
			if err != nil {
				return fmt.Errorf("recreate file: %w", err)
			}
			existingSize = 0
		}
	}

	// Check for errors
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("http status: %d", resp.StatusCode)
	}

	// Get total size from Content-Range or Content-Length
	var totalSize int64
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		// Format: bytes 100-199/1000
		var start, end, total int64
		fmt.Sscanf(cr, "bytes %d-%d/%d", &start, &end, &total)
		totalSize = total
	} else if cl := resp.Header.Get("Content-Length"); cl != "" {
		var n int64
		fmt.Sscanf(cl, "%d", &n)
		totalSize = existingSize + n
	}
	task.TotalSize = totalSize
	d.queue.UpdateTask(task.ID, map[string]interface{}{"total_size": totalSize})

	// Download with throttling
	buf := make([]byte, 16*1024) // 16KB chunks
	startTime := time.Now()
	bytesDownloaded := int64(0)

	for {
		select {
		case <-ctx.Done():
			task.Status = queue.StatusPaused
			d.queue.UpdateTask(task.ID, map[string]interface{}{"status": task.Status})
			return nil
		default:
		}
		// Throttle using rate limiter
		if err := d.limiter.WaitN(ctx, len(buf)); err != nil {
			return fmt.Errorf("rate limit: %w", err)
		}

		// Read chunk
		n, err := io.ReadFull(resp.Body, buf)
		if err == io.EOF {
			break
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return fmt.Errorf("read: %w", err)
		}
		// Check for context cancellation after read
		if ctx.Err() != nil {
			task.Status = queue.StatusPaused
			d.queue.UpdateTask(task.ID, map[string]interface{}{"status": task.Status})
			return nil
		}

		// Write chunk
		if _, err := file.Write(buf[:n]); err != nil {
			return fmt.Errorf("write: %w", err)
		}

		bytesDownloaded += int64(n)
		var taskSize = existingSize + bytesDownloaded

		// Update progress every 500ms
		if time.Since(startTime) > 500*time.Millisecond {
			duration := time.Since(startTime)
			speed := float64(bytesDownloaded) / duration.Seconds() / 1024 / 1024 // MB/s
			d.queue.UpdateTask(task.ID, map[string]interface{}{
				"size":     taskSize,
				"speed":    speed,
				"duration": duration,
			})
			startTime = time.Now()
			bytesDownloaded = 0
			existingSize = taskSize
		}
	}

	// Finalize
	duration := time.Since(startTime)
	if duration > 0 {
		speed := float64(task.Size) / duration.Seconds() / 1024 / 1024
		task.Speed = speed
	}

	task.Status = queue.StatusCompleted
	d.queue.UpdateTask(task.ID, map[string]interface{}{
		"status":   task.Status,
		"size":     task.Size,
		"speed":    task.Speed,
		"duration": task.Duration,
	})

	return nil
}

// resolveFilename determines the output filename
func (d *Downloader) resolveFilename(urlStr string) string {
	// Try Content-Disposition first (would need to be passed from response, but we don't have it yet)
	// For now, use URL path basename
	u, err := url.Parse(urlStr)
	if err != nil {
		// Hash on parse error
		hash := sha256.Sum256([]byte(urlStr))
		return fmt.Sprintf("%x", hash)
	}

	base := filepath.Base(u.Path)
	if base == "" || base == "/" {
		// No basename, use hash
		hash := sha256.Sum256([]byte(urlStr))
		return fmt.Sprintf("%x", hash)
	}

	// Sanitize filename
	base = strings.ReplaceAll(base, " ", "_")
	base = strings.ReplaceAll(base, "\"", "")
	base = strings.ReplaceAll(base, "'", "")

	return base
}
