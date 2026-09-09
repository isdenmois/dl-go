package server

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"dl-go/internal/config"
	"dl-go/internal/downloader"
	"dl-go/internal/queue"
)

//go:embed web/*
var webFS embed.FS

// Server holds the HTTP server state
type Server struct {
	queue      *queue.Queue
	config     *config.Config
	downloader *downloader.Downloader
}

// New creates a new Server
func New(q *queue.Queue, cfg *config.Config, d *downloader.Downloader) *Server {
	return &Server{
		queue:      q,
		config:     cfg,
		downloader: d,
	}
}

// Handler returns the chi router with all routes
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()

	// Middleware
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))

	// Web UI
	r.Get("/", s.handleIndex)

	// Static web assets (CSS, JS)
	fs, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	r.Get("/web/*", http.StripPrefix("/web/", http.FileServer(http.FS(fs))).ServeHTTP)

	// API routes
	r.Route("/api", func(r chi.Router) {
		r.Get("/queue", s.handleGetQueue)
		r.Post("/urls", s.handleAddUrls)
		r.Delete("/urls/{id}", s.handleCancelUrl)
		r.Post("/pause", s.handlePause)
		r.Post("/resume", s.handleResume)
		r.Post("/speed", s.handleSetSpeed)
		r.Get("/config", s.handleGetConfig)
		r.Put("/config", s.handleUpdateConfig)
	})

	return r
}

// handleIndex serves the embedded HTML
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

// handleGetQueue returns current queue state
func (s *Server) handleGetQueue(w http.ResponseWriter, r *http.Request) {
	tasks := s.queue.GetStatus()
	writeJSON(w, tasks)
}

// handleAddUrls adds URLs to the queue
func (s *Server) handleAddUrls(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URLs []string `json:"urls"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	var added []string
	var errors []string

	for _, url := range req.URLs {
		if err := s.queue.Add(url); err != nil {
			errors = append(errors, fmt.Sprintf("%s: %v", url, err))
		} else {
			added = append(added, url)
		}
	}

	// Save state after adding
	if len(added) > 0 {
		s.queue.Save()
	}

	writeJSON(w, map[string]interface{}{
		"added":  added,
		"errors": errors,
	})
}

// handleCancelUrl removes a task
func (s *Server) handleCancelUrl(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Path[len("/api/urls/"):]

	if err := s.queue.Cancel(id); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	// Save state after cancel
	s.queue.Save()

	writeEmptyJSON(w)
	w.WriteHeader(http.StatusOK)
}

// handlePause pauses a task
func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	if err := s.queue.Pause(req.ID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Save state after pause
	s.queue.Save()

	writeEmptyJSON(w)
	w.WriteHeader(http.StatusOK)
}

// handleResume resumes a paused task
func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	if err := s.queue.Resume(req.ID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Save state after resume
	s.queue.Save()

	writeEmptyJSON(w)
	w.WriteHeader(http.StatusOK)
}

// handleSetSpeed updates the global speed limit
func (s *Server) handleSetSpeed(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MBPS float64 `json:"mbps"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	if req.MBPS < 0 || req.MBPS > 1000 {
		http.Error(w, "invalid speed limit", http.StatusBadRequest)
		return
	}

	s.queue.SetSpeed(req.MBPS)
	s.downloader.SetSpeed(req.MBPS)
	s.config.SpeedLimitMBPS = req.MBPS

	// Save config
	s.config.Save(s.config.DataDir)

	w.WriteHeader(http.StatusOK)
}

// handleGetConfig returns current config
func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.config)
}

// handleUpdateConfig updates config
func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SpeedLimitMBPS   *float64   `json:"speed_limit_mbps"`
		MaxRetries       *int       `json:"max_retries"`
		RetryBaseDelayMS *int       `json:"retry_base_delay_ms"`
		SpeedPresets     *[]float64 `json:"speed_presets"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	if req.SpeedLimitMBPS != nil {
		s.config.SpeedLimitMBPS = *req.SpeedLimitMBPS
		s.queue.SetSpeed(*req.SpeedLimitMBPS)
		s.downloader.SetSpeed(*req.SpeedLimitMBPS)
	}
	if req.MaxRetries != nil {
		s.config.MaxRetries = *req.MaxRetries
	}
	if req.RetryBaseDelayMS != nil {
		s.config.RetryBaseDelayMS = *req.RetryBaseDelayMS
	}
	if req.SpeedPresets != nil {
		s.config.SpeedPresets = *req.SpeedPresets
	}

	// Save config
	if err := s.config.Save(s.config.DataDir); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, s.config)
}

// writeJSON writes a JSON response
func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func writeEmptyJSON(w http.ResponseWriter) {
	writeJSON(w, map[string]interface{}{})
}
