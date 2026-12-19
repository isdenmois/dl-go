// Package presentation is the outermost layer: an HTTP server that maps REST
// requests to the application service. It depends only on the application
// service and config, and is the only layer that knows about chi and the
// embedded web UI.
package presentation

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"dl-go/internal/application"
	"dl-go/internal/config"
	"dl-go/internal/domain"
)

//go:embed web/dist
var content embed.FS

// Server exposes the download manager over HTTP.
type Server struct {
	service *application.DownloadService
	config  *config.Config
	// cfgMu guards concurrent access to the config fields: PATCH handlers
	// mutate them while GET handlers read them.
	cfgMu sync.Mutex
}

// NewServer builds a server wired to the service and config.
func NewServer(svc *application.DownloadService, cfg *config.Config) *Server {
	return &Server{service: svc, config: cfg}
}

// Handler builds the chi router with standard middleware and the API/UI routes.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Logger, middleware.Recoverer, middleware.Timeout(30*time.Second))

	r.Get("/", s.handleIndex)

	r.Get("/api/downloads", s.handleList)
	r.Post("/api/downloads", s.handleAdd)
	r.Delete("/api/downloads/{id}", s.handleCancel)
	r.Post("/api/downloads/{id}/pause", s.handlePause)
	r.Post("/api/downloads/{id}/resume", s.handleResume)

	r.Get("/api/config", s.handleGetConfig)
	r.Patch("/api/config", s.handleUpdateConfig)

	return r
}

// handleIndex serves the embedded single-file web UI.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	data, err := content.ReadFile("web/dist/index.html")
	if err != nil {
		http.Error(w, "UI asset missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

// handleList returns all tasks.
func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.service.Status())
}

type addRequest struct {
	URLs []string `json:"urls"`
}

// handleAdd accepts one or more URLs, reporting added and per-URL errors.
func (s *Server) handleAdd(w http.ResponseWriter, r *http.Request) {
	var req addRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	added := make([]string, 0, len(req.URLs))
	errs := make([]string, 0)
	for _, url := range req.URLs {
		if err := s.service.Enqueue(r.Context(), url); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", url, err))
			continue
		}
		added = append(added, url)
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": added, "errors": errs})
}

// handleCancel removes a task and its partial file.
func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	if err := s.service.Cancel(chi.URLParam(r, "id")); err != nil {
		mapError(w, err)
		return
	}
	writeEmptyJSON(w, http.StatusOK)
}

// handlePause pauses a downloading task.
func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	if err := s.service.Pause(chi.URLParam(r, "id")); err != nil {
		mapError(w, err)
		return
	}
	writeEmptyJSON(w, http.StatusOK)
}

// handleResume resumes a paused/failed task.
func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	if err := s.service.Resume(chi.URLParam(r, "id")); err != nil {
		mapError(w, err)
		return
	}
	writeEmptyJSON(w, http.StatusOK)
}

// handleGetConfig returns the current config.
func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	s.cfgMu.Lock()
	snapshot := s.configSnapshotLocked()
	s.cfgMu.Unlock()
	writeJSON(w, http.StatusOK, snapshot)
}

// configSnapshotLocked copies the config (including its slice fields) so it can
// be marshaled without holding the lock. Callers must hold cfgMu.
func (s *Server) configSnapshotLocked() config.Config {
	cp := *s.config
	if s.config.SpeedPresets != nil {
		cp.SpeedPresets = slices.Clone(s.config.SpeedPresets)
	}
	return cp
}

type configPatch struct {
	SpeedLimitMBPS   *float64   `json:"speed_limit_mbps"`
	MaxRetries       *int       `json:"max_retries"`
	RetryBaseDelayMS *int       `json:"retry_base_delay_ms"`
	SpeedPresets     *[]float64 `json:"speed_presets"`
}

// handleUpdateConfig applies config changes: speed via the service (and
// throttle), retry policy via the service so it applies without a restart,
// then persists config.json. All config access is serialized under cfgMu.
func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var patch configPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.cfgMu.Lock()
	if patch.SpeedLimitMBPS != nil {
		// SetSpeed normalizes the limit (non-positive = unlimited, high values
		// clamp) and the effective value is what gets persisted.
		s.config.SpeedLimitMBPS = s.service.SetSpeed(*patch.SpeedLimitMBPS)
	}
	if patch.MaxRetries != nil || patch.RetryBaseDelayMS != nil {
		maxRetries, retryBaseMS := s.config.MaxRetries, s.config.RetryBaseDelayMS
		if patch.MaxRetries != nil {
			maxRetries = max(0, *patch.MaxRetries)
		}
		if patch.RetryBaseDelayMS != nil {
			retryBaseMS = max(0, *patch.RetryBaseDelayMS)
		}
		s.config.MaxRetries = maxRetries
		s.config.RetryBaseDelayMS = retryBaseMS
		s.service.SetRetryPolicy(maxRetries, time.Duration(retryBaseMS)*time.Millisecond)
	}
	if patch.SpeedPresets != nil {
		s.config.SpeedPresets = slices.Clone(*patch.SpeedPresets)
	}
	saveErr := s.config.Save(s.config.DataDir)
	snapshot := s.configSnapshotLocked()
	s.cfgMu.Unlock()

	if saveErr != nil {
		writeError(w, http.StatusInternalServerError, saveErr)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

// mapError translates domain sentinel errors to HTTP status codes.
func mapError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, domain.ErrInvalidState), errors.Is(err, domain.ErrEmptyURL):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, domain.ErrDuplicate):
		writeError(w, http.StatusConflict, err)
	default:
		writeError(w, http.StatusInternalServerError, err)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeEmptyJSON(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte("{}"))
}
