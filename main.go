// Command dl-go is a self-hosted HTTP download manager with a web UI. This file
// is the composition root: it wires the hexagonal layers together (config →
// persistence + download → application → presentation) and owns process lifecycle.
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

	"dl-go/internal/application"
	"dl-go/internal/config"
	"dl-go/internal/infrastructure/download"
	"dl-go/internal/infrastructure/persistence"
	"dl-go/internal/presentation"
)

func main() {
	var portFlag, dataDirFlag string
	flag.StringVar(&portFlag, "port", "", "Server port (overrides PORT env)")
	flag.StringVar(&dataDirFlag, "data-dir", "", "Data directory (overrides DL_DATA_DIR env)")
	flag.Parse()

	// Resolve data dir: flag > env > default.
	dataDir := config.Default().DataDir
	if dataDirFlag != "" {
		dataDir = dataDirFlag
	}
	if env := os.Getenv("DL_DATA_DIR"); env != "" {
		dataDir = env
	}

	// Load config (JSON defaults, ENV overrides), then apply CLI flags.
	// A corrupt config file is quarantined as config.json.corrupt and defaults
	// are returned, so warn and keep running instead of refusing to start.
	cfg, err := config.Load(dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to load config: %v\n", err)
	}
	if dataDirFlag != "" {
		cfg.DataDir = dataDirFlag
	}
	if portFlag != "" {
		cfg.Port = portFlag
	}

	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create data dir: %v\n", err)
		os.Exit(1)
	}

	// Wire the stack inward: persistence + download (infra) → application → presentation.
	repo := persistence.NewJSONRepository(cfg.DataDir)
	engine := download.NewHTTPEngine(cfg.DataDir, repo)
	svc := application.NewDownloadService(repo, engine, cfg.MaxRetries, time.Duration(cfg.RetryBaseDelayMS)*time.Millisecond)
	srv := presentation.NewServer(svc, cfg)

	// Restore persisted tasks (warn, do not fail on error).
	if err := repo.Load(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to load state: %v\n", err)
	}
	engine.SetRateLimit(int64(cfg.SpeedLimitMBPS * 1024 * 1024))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		fmt.Println("\nShutting down...")
		cancel()
	}()

	// Start the download loop in the background.
	go svc.Run(ctx)

	// Periodic state save.
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := repo.Save(); err != nil {
					fmt.Fprintf(os.Stderr, "Failed to save state: %v\n", err)
				}
			}
		}
	}()

	addr := fmt.Sprintf(":%s", cfg.Port)
	fmt.Printf("dl-go starting on http://localhost:%s\n", cfg.Port)
	fmt.Printf("Data directory: %s\n", cfg.DataDir)
	fmt.Printf("Speed limit: %.1f MB/s\n", cfg.SpeedLimitMBPS)

	httpSrv := &http.Server{Addr: addr, Handler: srv.Handler()}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to listen on %s: %v\n", addr, err)
		os.Exit(1)
	}

	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		fmt.Fprintf(os.Stderr, "Server shutdown error: %v\n", err)
	}

	if err := repo.Save(); err != nil {
		fmt.Fprintf(os.Stderr, "Final save failed: %v\n", err)
	}
}
