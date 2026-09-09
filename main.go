package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dl-go/internal/config"
	"dl-go/internal/downloader"
	"dl-go/internal/queue"
	"dl-go/internal/server"
)

func main() {
	// Parse flags
	var portFlag string
	var dataDirFlag string

	flag.StringVar(&portFlag, "port", "", "Server port (overrides DL_PORT env)")
	flag.StringVar(&dataDirFlag, "data-dir", "", "Data directory (overrides DL_DATA_DIR env)")
	flag.Parse()

	// Determine data dir: flag > env > default
	dataDir := config.Default().DataDir
	if dataDirFlag != "" {
		dataDir = dataDirFlag
	}
	if env := os.Getenv("DL_DATA_DIR"); env != "" {
		dataDir = env
	}

	// Load config (ENV overrides JSON)
	cfg, err := config.Load(dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load config: %v\n", err)
		os.Exit(1)
	}

	// Override with flags if set
	if dataDirFlag != "" {
		cfg.DataDir = dataDirFlag
	}
	if portFlag != "" {
		cfg.Port = portFlag
	}

	// Create download dir if missing
	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create data dir: %v\n", err)
		os.Exit(1)
	}

	// Create queue
	q := queue.New(cfg.DataDir, cfg.SpeedLimitMBPS, cfg.MaxRetries, cfg.RetryBaseDelayMS)

	// Load existing state
	if err := q.Load(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to load state: %v\n", err)
	}

	// Create downloader
	d := downloader.New(q, cfg.DataDir, cfg.SpeedLimitMBPS, cfg.MaxRetries, cfg.RetryBaseDelayMS)

	// Create server
	s := server.New(q, cfg, d)

	// Setup context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigChan
		fmt.Println("\nShutting down...")
		cancel()
	}()

	// Start downloader in background
	go d.Run(ctx)

	// Start periodic state saving
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := q.Save(); err != nil {
					fmt.Fprintf(os.Stderr, "Failed to save state: %v\n", err)
				}
			}
		}
	}()

	// Start server
	addr := fmt.Sprintf(":%s", cfg.Port)
	fmt.Printf("dl-go starting on http://localhost:%s\n", cfg.Port)
	fmt.Printf("Data directory: %s\n", cfg.DataDir)
	fmt.Printf("Speed limit: %.1f MB/s\n", cfg.SpeedLimitMBPS)

	// Create HTTP server
	srv := &http.Server{
		Addr:    addr,
		Handler: s.Handler(),
	}

	// Create listener
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to listen on %s: %v\n", addr, err)
		os.Exit(1)
	}

	// Start server in background
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
			os.Exit(1)
		}
	}()

	// Wait for context cancellation
	<-ctx.Done()

	// Shutdown server with 10s timeout
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		fmt.Fprintf(os.Stderr, "Server shutdown error: %v\n", err)
	}

	// Final state save on shutdown
	if err := q.Save(); err != nil {
		fmt.Fprintf(os.Stderr, "Final save failed: %v\n", err)
	}
}
