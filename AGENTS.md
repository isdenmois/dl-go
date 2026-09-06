# Repository Guidelines

## Project Overview

`dl-go` is a self-hosted download manager with a web UI. It provides a REST API and a single-page web dashboard for managing a queue of HTTP downloads with throttling, retry logic, resume support, and persistent state.

## Architecture & Data Flow

```
┌─────────────┐     ┌──────────────┐     ┌──────────────────┐     ┌──────────────┐
│  main.go    │────▶│  config      │────▶│  queue.Queue     │────▶│  server      │
│  (wiring)   │     │  (Load/Save)  │     │  (tasks + state) │     │  (chi router)│
└─────────────┘     └──────────────┘     └────────┬─────────┘     └──────────────┘
                                                  │
                                                  ▼
                                         ┌──────────────────┐
                                         │  downloader      │
                                         │  (Run loop)      │
                                         │  - rate limiter  │
                                         │  - retry w/ backoff│
                                         │  - resume support │
                                         └──────────────────┘
```

**Data flow:**
1. **Config** (`internal/config`): Loads defaults → JSON file (`data/config.json`) → ENV overrides (`DL_DATA_DIR`, `DL_PORT`).
2. **Queue** (`internal/queue`): Thread-safe task store (`sync.RWMutex`). Tasks flow through a buffered channel (`chan *DownloadTask`, capacity 1000) to the downloader. State persists to `data/state/state.json`.
3. **Downloader** (`internal/downloader`): Background goroutine consumes from the channel. Uses `golang.org/x/time/rate` for byte-level throttling. Supports HTTP Range resume and exponential backoff retries.
4. **Server** (`internal/server`): Chi router with middleware (Logger, Recoverer, Timeout 30s). Serves the embedded web UI at `GET /` and REST API under `/api/*`.

**Task lifecycle:** `pending` → `downloading` → `completed` | `failed` | `paused`

## Key Directories

| Path | Purpose |
|---|---|
| `internal/config/` | Configuration loading (JSON + ENV), defaults |
| `internal/queue/` | Download task queue, state persistence, task lifecycle |
| `internal/downloader/` | Throttled HTTP downloads, retry with exponential backoff, resume via Range header |
| `internal/server/` | HTTP API (chi), embedded web UI (`web/index.html` via `go:embed`) |
| `data/` | Runtime data: downloads, `config.json`, `state/state.json` (gitignored) |

## Development Commands

```bash
# Build
just build          # → dist/dl-go

# Run (development)
go run .                    # defaults: port 8080, data dir ./data
go run . -port=9090 -data-dir=./data

# Run with env overrides
DL_PORT=9090 DL_DATA_DIR=./data go run .

# Test (no test files currently exist)
go test ./...
```

## Code Conventions & Common Patterns

**Error handling:**
- Use `fmt.Errorf("context: %w", err)` for wrapping.
- Return explicit errors; do not use panics in library code.
- Server handlers use `http.Error` for client errors, `writeJSON` for successful responses.

**Dependency injection:**
- Each package exposes a `New(...)` constructor that receives its dependencies.
- `main.go` wires the full stack: `config → queue → downloader → server`.

**Async patterns:**
- Background goroutines: `go d.Run(ctx)` for the download loop, `go func() { ... }()` for periodic state saving.
- Context cancellation: `context.WithCancel` + signal handling for graceful shutdown.
- Channel dispatch: `queue.Chan()` is a buffered channel (capacity 1000) that feeds the downloader.

**State management:**
- `Queue` uses `sync.RWMutex` for thread-safe task access.
- `UpdateTask` accepts `map[string]interface{}` for flexible field updates (used by the downloader for progress).
- State persists to `data/state/state.json` on periodic save and graceful shutdown.
- `GetStatus()` returns deep copies to prevent external mutation.

**Rate limiting:**
- `golang.org/x/time/rate` converts MB/s to bytes/sec and uses `rate.Every` for token bucket.
- `SetSpeed` recreates the limiter when the speed limit changes.

## Important Files

| File | Role |
|---|---|
| `main.go` | Entry point: flag parsing, config loading, wiring, signal handling, graceful shutdown |
| `internal/config/config.go` | Config struct, `Default()`, `Load()` (JSON + ENV), `Save()` |
| `internal/queue/queue.go` | `DownloadTask` struct, status constants, `Queue` with `Add/GetStatus/Pause/Resume/Cancel/UpdateTask/Save/Load` |
| `internal/downloader/downloader.go` | `Downloader` with `Run/download/executeDownload/resolveFilename`, rate limiting, retry, resume |
| `internal/server/server.go` | `Server` with `Handler()` (chi routes), `handleIndex` (embedded UI), API handlers |
| `internal/server/web/index.html` | Single-file web dashboard (HTML/CSS/JS, no build step) |

**REST API endpoints:**

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/` | Web UI (embedded HTML) |
| `GET` | `/api/queue` | Current queue state |
| `POST` | `/api/urls` | Add URLs to queue |
| `DELETE` | `/api/urls/{id}` | Cancel/remove a task |
| `POST` | `/api/pause` | Pause a downloading task |
| `POST` | `/api/resume` | Resume a paused/failed task |
| `POST` | `/api/speed` | Update global speed limit |
| `GET` | `/api/config` | Get current config |
| `PUT` | `/api/config` | Update config |

## Runtime/Tooling Preferences

- **Go version:** 1.27.1 (required)
- **Dependencies:**
  - `github.com/go-chi/chi/v5` — HTTP router + middleware
  - `golang.org/x/time` — rate limiting
- **Build tool:** [`just`](https://github.com/casey/just) (justfile at repo root)
- **Web UI:** Single-file HTML embedded via `go:embed` — no frontend build step needed.
- **Data directory:** `./data` by default; override with `-data-dir` flag or `DL_DATA_DIR` env. Gitignored.

## Testing & QA

- **No test files exist** in the repository currently.
- Run tests with: `go test ./...`
- No coverage configuration or expectations.
- **QA approach:** Smoke-test by running the server and exercising the web UI or REST API directly.
  ```bash
  # Start server
  go run . -port=8080

  # Add a URL
  curl -X POST http://localhost:8080/api/urls \
    -H 'Content-Type: application/json' \
    -d '{"urls":["https://example.com/file.txt"]}'

  # Check queue
  curl http://localhost:8080/api/queue
  ```
