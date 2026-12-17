// Command tool-runner exposes a constrained argv-only job API over a Unix
// socket. It is intended to run inside the isolated Kali service, never on the
// host and never with access to Artex or LiteLLM credentials.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"artex.local/artex/internal/toolrunner"
)

func main() {
	socket := flag.String("socket", envString("ARTEX_TOOL_RUNNER_SOCKET", "/run/artex-tool-runner/runner.sock"), "Unix socket path")
	workspace := flag.String("workspace", envString("ARTEX_TOOL_RUNNER_WORKSPACE", "/workspace"), "ephemeral job workspace")
	sharedWorkspace := flag.String("shared-workspace", envString("ARTEX_TOOL_RUNNER_SHARED_WORKSPACE", ""), "shared Artex artifact workspace")
	concurrency := flag.Int("max-concurrency", envInt("ARTEX_TOOL_RUNNER_MAX_CONCURRENCY", 4), "maximum concurrent jobs")
	maxJobs := flag.Int("max-jobs", envInt("ARTEX_TOOL_RUNNER_MAX_JOBS", 64), "maximum retained running, queued, and recent jobs")
	outputBytes := flag.Int("max-output-bytes", envInt("ARTEX_TOOL_RUNNER_MAX_OUTPUT_BYTES", 8<<20), "captured output limit per job")
	flag.Parse()

	runner, err := toolrunner.New(toolrunner.Config{Workspace: *workspace, SharedWorkspace: *sharedWorkspace, MaxConcurrency: *concurrency, MaxJobs: *maxJobs, MaxOutputBytes: *outputBytes})
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(*socket), 0o750); err != nil {
		log.Fatalf("create socket directory: %v", err)
	}
	_ = os.Remove(*socket)
	listener, err := net.Listen("unix", *socket)
	if err != nil {
		log.Fatalf("listen on Unix socket: %v", err)
	}
	defer listener.Close()
	if err := os.Chmod(*socket, 0o660); err != nil {
		log.Fatalf("secure Unix socket: %v", err)
	}

	server := &http.Server{
		Handler:           runner.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("Artex Kali tool runner listening on %s (concurrency=%d, max_jobs=%d)", *socket, *concurrency, *maxJobs)
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func envString(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		fmt.Fprintf(os.Stderr, "%s must be a positive integer\n", key)
		os.Exit(64)
	}
	return parsed
}
