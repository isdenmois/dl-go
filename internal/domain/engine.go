package domain

import "context"

// DownloadEngine is the transfer port: perform exactly one HTTP download of
// task.URL to task.Filename, with Range-based resume. Implemented in
// infrastructure (HTTP engine). It returns, not retries; the application
// service owns the retry/backoff state machine. SetRateLimit changes the
// byte-level throttle.
type DownloadEngine interface {
	Download(ctx context.Context, task *DownloadTask) error
	SetRateLimit(bytesPerSec int64)
}
