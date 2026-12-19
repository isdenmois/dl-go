# dl-go

A self-hosted download manager with a web UI. Point it at URLs, and it queues
them, throttles the transfers, retries failures with exponential backoff, and
resumes interrupted downloads from where they left off.

Single Go binary, single-page Vue UI embedded into it, JSON state on disk — no
database, no external services.

## Features

- **Queue with resume** — interrupted or restarted downloads continue via HTTP
  `Range` requests instead of starting over.
- **Global speed limit** — token-bucket throttling with presets, custom values,
  or no limit at all, changeable at runtime.
- **Retry with backoff** — failed downloads retry up to a configurable number
  of times with exponential backoff (`base × 2^(N-1)`).
- **Pause / resume / cancel** per task from the UI.
- **Persistent state** — the queue survives restarts; partial files are kept
  and resumed automatically.
- **Self-contained** — one binary with the UI embedded; optional Docker image
  with privilege dropping.

## Quick start

### Docker

```bash
docker run -d -p 8080:8080 \
  -v dl-go-data:/data \
  -e PUID=1000 -e PGID=1000 \
  ghcr.io/example/dl-go:latest
```

Open http://localhost:8080. Downloads land in the `/data` volume; set `PUID` /
`PGID` to the uid/gid that should own the files (the entrypoint drops
privileges via `setpriv`).

### From source

Requires Go 1.27+ and [Bun](https://bun.sh) (the UI is built into the binary):

```bash
just build          # builds the web UI, then dist/dl-go
./dist/dl-go        # serves on :8080, data in ./data
```

Or run without building the UI artifact:

```bash
go run . -port=9090 -data-dir=./data
```

For frontend development with hot reload, use `just dev` (Go server + Vite
dev server; Vite proxies `/api` to the Go server).

## Configuration

Config is resolved as: defaults → `config.json` in the data dir → ENV
overrides. The UI's settings panel edits the same file.

| Setting | `config.json` key | ENV | Default |
|---|---|---|---|
| Data directory | `data_dir` | `DL_DATA_DIR` | `./data` |
| Listen port | `port` | `PORT` | `8080` |
| Speed limit (MB/s) | `speed_limit_mbps` | — | `10` |
| Max retries | `max_retries` | — | `8` |
| Retry base delay (ms) | `retry_base_delay_ms` | — | `10000` |
| Speed presets | `speed_presets` | — | `[3, 5, 8, 10]` |

**Speed limit semantics:** a non-positive value (including the UI's "No
limit" button, stored as `-1`) means unlimited; positive values are clamped to
`1000` MB/s. Changes apply immediately, without a restart.

**Retry policy:** a download that fails retries up to `max_retries` times; the
delay before retry *N* is `retry_base_delay_ms × 2^(N-1)`. Pausing or
cancelling a task stops its retry sequence.

## Data layout

```
data/
├── config.json          # settings (written atomically)
├── state/
│   └── state.json       # task queue (written atomically, every 5s + on exit)
└── <filename>           # downloaded/partial files, named from the URL
```

- Completed tasks are dropped from `state.json` on save; their files stay in
  the data dir.
- If a JSON state file is ever corrupt (e.g. killed mid-write by an older
  version), it is moved aside as `<file>.corrupt` so it can be recovered, and
  dl-go starts fresh instead of overwriting it.
- Cancelled tasks have their partial file deleted.

## REST API

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/` | Web UI |
| `GET` | `/api/downloads` | List all tasks |
| `POST` | `/api/downloads` | Add URLs — body `{"urls": ["https://…"]}` |
| `DELETE` | `/api/downloads/{id}` | Cancel/remove a task and its partial file |
| `POST` | `/api/downloads/{id}/pause` | Pause a downloading task |
| `POST` | `/api/downloads/{id}/resume` | Resume a paused/failed task |
| `GET` | `/api/config` | Get current config |
| `PATCH` | `/api/config` | Update config (partial body, e.g. `{"speed_limit_mbps": 5}`) |

Task statuses: `pending` → `downloading` → `completed` | `failed` | `paused`.
Task IDs are [UUIDv7](https://www.rfc-editor.org/rfc/rfc9562#name-version-7),
so they sort by creation time.

> **Note:** the API has no authentication. Keep the port on a trusted network
> or put it behind a reverse proxy with auth.

## Development

```bash
just dev          # Go server + Vite dev server with HMR
just build        # web UI build + Go binary → dist/dl-go
just test         # go test ./...
just web-test     # vitest (run from web/)
just lint         # go vet ./...
just web-lint     # biome check (run from web/)
just format       # gofmt + biome --write
just hooks        # install git hooks (lefthook: lint on commit, tests on push)
```

Architecture: hexagonal (ports & adapters) — `domain` (entity + state machine +
ports) ← `application` (orchestration, retry loop) ← `infrastructure` (HTTP
engine, JSON persistence) and `presentation` (chi REST API + embedded UI). See
[AGENTS.md](AGENTS.md) for the detailed contributor guide.

## License

No license file has been added yet — add one before publishing.