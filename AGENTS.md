# Repository Guidelines

## Project Overview

`dl-go` is a self-hosted download manager with a web UI. The backend exposes a REST API; the frontend is a Vue 3 single-page dashboard (Pinia store, UnoCSS utility classes) built with Vite/Bun into a single HTML file that the Go backend embeds and serves. The dashboard manages a queue of HTTP downloads with throttling, retry logic, resume support, and persistent state.

## Architecture & Data Flow

Hexagonal (ports-and-adapters) architecture. The innermost `domain` layer declares interfaces (ports); outer layers implement them. No inner package imports outer packages.

```
┌──────────────────┐     ┌──────────────────┐     ┌──────────────────┐
│ presentation/    │────▶│ application/     │────▶│ domain/          │
│ (chi HTTP + UI)  │◀────│ (DownloadService)│◀────│ (Task, Engine,   │
│                  │     │ (orchestration)  │     │  Repository)     │
│ routes + embed   │     │                  │     │ (pure Go, no     │
└──────────────────┘     └──────────────────┘     │  deps)           │
                                                  └────────┬─────────┘
                                                           │
                                          ┌────────────────┴────────────────┐
                                          │              │                    │
                                          ▼              ▼                    ▼
                                  ┌──────────────┐ ┌──────────────┐ ┌──────────────┐
                                  │ infrastructure│ │ infrastructure│ │ config/      │
                                  │ download/     │ │ persistence/  │ │ (defaults    │
                                  │ (HTTPEngine)  │ │ (JSON file)   │ │  + ENV)      │
                                  └──────────────┘ └──────────────┘ └──────────────┘
```

**Data flow:**
1. **Config** (`internal/config`): Defaults → JSON file (`data/config.json`) → ENV overrides (`DL_DATA_DIR`, `PORT`).
2. **Domain** (`internal/domain`): `DownloadTask` entity, `Status` type, state machine (`TransitionTo`), sentinel errors, and two port interfaces — `TaskRepository` and `DownloadEngine`.
3. **Application** (`internal/application`): `DownloadService` owns the consume loop (buffered channel, capacity 1000), per-task cancellation, and the retry/backoff state machine (`retryBase * 2^(N-1)`). Task IDs are UUIDv7.
4. **Infrastructure** (`internal/infrastructure`):
   - **Download** (`download.HTTPEngine`): Throttled HTTP transfer with Range-based resume. `golang.org/x/time/rate` token bucket (swapped atomically); starts at a 10 MB/s default until the loaded config is applied, and `SetRateLimit(<= 0)` means unlimited.
   - **Persistence** (`persistence.JSONRepository`): JSON file at `<dataDir>/state/state.json`, written atomically (temp + rename). Saves omit completed tasks and live progress; restores skip completed tasks on restart; a corrupt file is quarantined as `state.json.corrupt` instead of being overwritten.
5. **Presentation** (`internal/presentation`): Chi router with Logger, Recoverer, 30s timeout middleware. Embeds the built frontend at `internal/presentation/web/dist/index.html` (see build pipeline below) and serves it at `GET /`; REST API under `/api/*`.

**Frontend build pipeline:** the Vue source lives in `web/` (Vite `build.outDir` → `internal/presentation/web/dist`). `web/dist/` is gitignored, so `just web-build` (or the Docker build step) must produce it before `go build` (the `//go:embed web/dist` directive requires the directory to exist). `web/` proxies `/api` to the Go server in dev mode.

**Task lifecycle:** `pending` → `downloading` → `completed` | `failed` | `paused`

**State machine transitions:**

| From | Allowed to |
|---|---|
| `pending` | `downloading` |
| `downloading` | `paused`, `completed`, `failed` |
| `paused` | `pending` |
| `failed` | `pending` |
| `completed` | *(terminal)* |
| `failed` | *(terminal unless resumed)* |

## Key Directories

| Path | Purpose |
|---|---|
| `internal/domain/` | `DownloadTask` entity, `Status` type, state machine, `TaskRepository`/`DownloadEngine` port interfaces |
| `internal/application/` | `DownloadService` orchestration: channel loop, retry/backoff, `Enqueue/Pause/Resume/Cancel/SetSpeed/SetRetryPolicy/Save` |
| `internal/presentation/` | HTTP API (chi), embedded web UI, REST handlers, JSON helpers |
| `internal/config/` | Config struct, `Default()`, `Load()` (JSON + ENV), `Save()` |
| `internal/infrastructure/download/` | `HTTPEngine` — throttled HTTP, Range resume, progress reporting through repo |
| `internal/infrastructure/persistence/` | `JSONRepository` — file-backed task storage with state serialization |
| `data/` | Runtime data: downloads, `config.json`, `state/state.json` (gitignored) |
| `web/` | Vue 3 frontend: components, Pinia store, UnoCSS styling, Vite build → `internal/presentation/web/dist`; Vitest tests colocated next to the files they test (e.g. `src/components/TaskCard.test.ts`); shared helpers in `src/test/` |

## Development Commands

```
# Build (must build frontend before `go build` so the embed target exists)
just web-build        # → internal/presentation/web/dist (bun install + vite build)
just build           # → dist/dl-go (web-build then go build)

# Run (development)
go run .                    # embedded dist; defaults: port 8080, data dir ./data
go run . -port=9090 -data-dir=./data

# Run with env overrides
PORT=9090 DL_DATA_DIR=./data go run .

# Development server (Go + Vite HMR together, Vite proxies /api)
just dev

# Test (Go)
just test                 # → go test ./...

# Test (frontend)
bun run test             # → vitest run  (also: `bun run typecheck`, `bun run build`)

# Lint / format
just lint             # → go vet ./...
just web-lint         # → biome check (run from web/)
just format           # → gofmt + biome check --write (whole repo)

# Git hooks (lefthook: format+lint on pre-commit, tests on pre-push)
just hooks            # install/update hooks (also automatic via bun install in web/)
```

**Git hooks (lefthook):** configured in `lefthook.yml`; lefthook is a devDependency of `web/` (listed in `trustedDependencies` so its postinstall registers hooks on `bun install`). Pre-commit: `gofmt` on staged `*.go` (fixes auto-staged), `go vet ./...`, Biome format + lint when `web/**` files are staged. Pre-push: `just test` + `just web-test` in parallel.

## Code Conventions & Common Patterns

**Architecture rules:**
- Inner packages (`domain`, `config`) never import outer packages.
- `infrastructure` implements domain ports (compile-time checks via `var _ domain.X = (*Y)(nil)`).
- `application` depends only on `domain`. `presentation` depends on `application` + `config`.

**Error handling:**
- Domain sentinel errors (`ErrEmptyURL`, `ErrDuplicate`, `ErrNotFound`, `ErrInvalidState`) are package-level variables so callers use `errors.Is`.
- Infrastructure wrapping uses `fmt.Errorf("context: %w", err)`.
- Presentation maps domain errors to HTTP codes via `mapError`: 404 → NotFound, 400 → BadRequest, 409 → Conflict, 500 → internal.

**Dependency injection:**
- Each package exposes a `New(...)` constructor.
- `main.go` is the composition root: `config → persistence → download → application → presentation`.

**Async patterns:**
- `DownloadService.Run(ctx)` goroutine consumes from a buffered channel (capacity 1000).
- Per-task cancellation: `context.WithCancel` stored in a `map[string]context.CancelFunc`, keyed by task ID.
- Graceful shutdown: `signal.Notify` on SIGINT/SIGTERM → `cancel()` → HTTP server shutdown (10s timeout) → final `repo.Save()`.
- Periodic state save every 5 seconds via ticker goroutine.

**Channel dispatch:**
- `queue()` is non-blocking (best-effort `select` with `default`) and dedupes by task ID via a `queued` set: the startup restore and a concurrent `Enqueue` can race on the same task, and deduping guarantees it is processed exactly once. The set is cleared when the loop's iteration for that ID exits.
- Because a winding-down iteration (pause → cancel) may drop a concurrent `Resume` push, the iteration re-queues the task on exit while it is still pending (`requeueIfPending`), and shutdown uses the guarded `repo.Pause` transition so a newer user action is never clobbered.
- The loop re-checks the repository before downloading: a task cancelled while queued is skipped, never downloaded (no orphan files).
- On enqueue failure, the task is rolled back via `repo.Cancel()` and the context error returned.

**Rate limiting:**
- `golang.org/x/time/rate` token bucket held in an `atomic.Pointer[rate.Limiter]` (SetRateLimit runs on API goroutines while downloads read it). `SetRateLimit(bytesPerSec <= 0)` means unlimited (limiter dropped); the service normalizes non-positive speeds to the `UnlimitedSpeedMBPS` (-1) sentinel and clamps above 1000.
- `WaitN(ctx, len(buf))` called before each read from HTTP response body.
- `SetRetryPolicy(maxRetries, retryBase)` lets `PATCH /api/config` apply retry changes to the running service without a restart; the loop snapshots the policy per task.

**Download engine (HTTP):**
- Fresh downloads: `Content-Length` gives total; `Content-Type` checked.
- Resume: `Range: bytes=<existing>-` header; server returns 206 PartialContent → continue; 416 Not Satisfiable → delete partial, restart; other → restart.
- Progress published through repo port every 500ms (under repo lock to avoid races with API reads).
- Filename resolved from URL path basename; SHA-256 hash fallback on parse failure.

**State management:**
- `JSONRepository` owns data dir; deletes partial files on `Cancel`.
- `Save()` writes `state/state.json` with `persistedTask` shape (drops live progress and completed tasks), atomically via temp file + rename; disk I/O happens outside the repo lock.
- `Load()` restores non-terminal tasks on startup so they resume from partials via Range. A corrupt `state.json` is moved to `state.json.corrupt` (so the next Save cannot overwrite it) and the error is surfaced; the server still starts. `config.json` behaves the same way (`config.json.corrupt`), and a corrupt config falls back to defaults with a warning instead of refusing to start.
- `GetStatus()` returns deep copies to prevent external mutation.

**Task ID generation:**
- UUIDv7 (`github.com/google/uuid`): leading 48 bits are a Unix ms timestamp, so IDs sort by creation time; the rest is random. No collision check needed.

**Config concurrency:**
- The presentation layer guards all `config.Config` field access with a mutex and serves GETs from a deep snapshot (cloning slice fields), because PATCH handlers mutate while GET handlers read.

## Important Files

| File | Role |
|---|---|
| `main.go` | Composition root: flag parsing, config, wiring, signal handling, startup restore, periodic save, graceful shutdown |
| `internal/domain/task.go` | `DownloadTask` struct, `Status` type, state machine (`TransitionTo`), `IsTerminal()`, sentinel errors |
| `internal/domain/repository.go` | `TaskRepository` port interface (Add/GetStatus/GetTask/SetProgress/SetRetries/SetStatus/SetFilename/Pause/Resume/Cancel/Save/Load) |
| `internal/domain/engine.go` | `DownloadEngine` port interface (Download/SetRateLimit) |
| `internal/application/service.go` | `DownloadService`: channel loop, retry/backoff state machine, queue dedupe, Enqueue/Pause/Resume/Cancel/SetSpeed/SetRetryPolicy/Save, UUIDv7 IDs |
| `internal/presentation/server.go` | Chi router, REST handlers, embedded UI, JSON helpers, error mapping |
| `internal/presentation/web/dist/` | Built Vue bundle (single HTML file) — gitignored build artifact, produced by `just web-build`, embedded via `//go:embed web/dist` |
| `internal/config/config.go` | Config struct with defaults, `Load()` (JSON+ENV), `Save()` |
| `internal/infrastructure/download/http_engine.go` | `HTTPEngine`: throttled HTTP, Range resume, progress reporting, filename resolution |
| `internal/infrastructure/persistence/json_repository.go` | `JSONRepository`: file-backed task persistence, serialization, partial file cleanup |
| `web/src/main.ts` | Vite entry: registers Pinia, mounts the app |
| `web/src/App.vue` | Root: URL input box, task list, settings; polls `/api/downloads` every 1s |
| `web/src/stores/downloads.ts` | Pinia store: refresh/addUrls/pause/resume/cancel/setSpeed/saveConfig, toast, `sortedTasks` getter |
| `web/src/components/*.vue` | `TaskCard`, `SpeedControl`, `SettingsPanel`, `Toast`, `ThroughputMeter` |
| `web/src/style.css` | Global CSS: light color scheme, focus-visible outline, reduced-motion override |
| `web/src/lib/api.ts` | wretch API client with error mapping + `setFetchImpl` test seam |
| `web/src/types.ts` | TypeScript types: `DownloadTask`, `Config`, `AddResult` |
| `web/vite.config.ts` | Vite + Vue + UnoCSS + single-file plugin; `outDir` → dist; `/api` proxy; vitest config |
| `web/package.json` | Scripts: `dev`, `build`, `test` (vitest), `typecheck` (vue-tsc) |
| `entrypoint.sh` | Docker entrypoint: drops privileges via `setpriv` to `PUID:PGID` |
| `Dockerfile` | Multi-stage: Vite build → Go build; copies built frontend into the embed path |

## REST API Endpoints

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/` | Web UI (embedded HTML) |
| `GET` | `/api/downloads` | List all tasks |
| `POST` | `/api/downloads` | Add one or more URLs (body: `{"urls": [...]}`) |
| `DELETE` | `/api/downloads/{id}` | Cancel/remove a task and partial file |
| `POST` | `/api/downloads/{id}/pause` | Pause a downloading task |
| `POST` | `/api/downloads/{id}/resume` | Resume a paused/failed task |
| `GET` | `/api/config` | Get current config |
| `PATCH` | `/api/config` | Update config (partial body: `{"speed_limit_mbps": 5.0, ...}`) |

## Runtime/Tooling Preferences

- **Go version:** 1.27.1 (required)
- **Go dependencies:**
  - `github.com/go-chi/chi/v5` — HTTP router + middleware
  - `github.com/google/uuid` — UUIDv7 task IDs
  - `github.com/stretchr/testify` — testing assertions
  - `golang.org/x/time` — rate limiting
  - `go.yaml.in/yaml/v3` — indirect
- **Frontend tooling:** Bun (package manager), Vite 7 (bundler/dev server), Vue 3.5 (UI framework), Pinia 3 (state store), wretch (HTTP client), UnoCSS 66 (utility classes, compiled into the single-file build), TypeScript 5, Vitest 3 + @vue/test-utils (unit tests), Biome 2 (lint + format).
- **Build tool:** [`just`](https://github.com/casey/just) (justfile at repo root)
- **Git hooks:** [`lefthook`](https://lefthook.dev) (`lefthook.yml` at repo root, binary from `web/` devDependencies)
- **Docker:** Multi-stage `Dockerfile` (Vite build → Go build), privilege drop via `entrypoint.sh` (`setpriv`), `DL_DATA_DIR` volume.
- **Web UI:** Vue SPA built by Vite into a single HTML file at `internal/presentation/web/dist/index.html`, embedded via `//go:embed web/dist` and served at `GET /`.
- **Data directory:** `./data` by default; override with `-data-dir` flag or `DL_DATA_DIR` env. Gitignored.

## Testing & QA

**Two suites run separately.** Backend with `just test` (`go test ./...`); frontend with `bun run test` (vitest in jsdom, run from `web/`). Both suites also run automatically on `git push` via lefthook. Coverage:

| Package | Tests cover |
|---|---|
| `domain` | Task creation, state transitions (allowed + disallowed), `IsTerminal()` |
| `config` | Defaults, JSON merge, ENV override, invalid JSON, save/load round-trip |
| `application` | Enqueue (valid, empty, duplicate), Pause/Resume/Cancel errors, SetSpeed clamping, Run completion, retry-then-success, permanent failure, context-cancel (pause) |
| `presentation` | All HTTP handlers: list, add (valid/bad-json/duplicate), cancel, pause, resume, config get/patch, index |
| `infrastructure/persistence` | Save/load round-trip, dropped fields, legacy file handling, duplicate rejection, copy protection, pause/resume transitions, cancel with partial file deletion, progress updates |
| `infrastructure/download` | Filename resolution, successful download, HTTP error status, resume (partial content, not satisfiable, no range support), rate limit recreation, context cancellation |
| `web/` (`vitest`) | Components (`SettingsPanel`, `SpeedControl`, `TaskCard`), Pinia store actions, API client error mapping via `mockFetch` seam |

**Smoke test:**
```bash
# Start server
go run . -port=8080

# Add a URL
curl -X POST http://localhost:8080/api/downloads \
  -H 'Content-Type: application/json' \
  -d '{"urls":["https://example.com/file.txt"]}'

# Check queue
curl http://localhost:8080/api/downloads

# Pause a task
curl -X POST http://localhost:8080/api/downloads/{id}/pause

# Update speed limit
curl -X PATCH http://localhost:8080/api/config \
  -H 'Content-Type: application/json' \
  -d '{"speed_limit_mbps": 5.0}'
```
