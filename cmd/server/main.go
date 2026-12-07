// Command server runs the Call Allocation Service.
//
//	PORT       port to listen on (default 8080)
//	LOG_LEVEL  debug, info, warn or error (default info)
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/matyhattam/pexip-call-allocation-service/internal/allocator"
	"github.com/matyhattam/pexip-call-allocation-service/internal/api"
)

// shutdownTimeout is how long in-flight requests get to finish after a
// shutdown signal. Kubernetes' terminationGracePeriodSeconds must be longer.
const shutdownTimeout = 10 * time.Second

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type config struct {
	port     string
	logLevel slog.Level
}

func loadConfig() (config, error) {
	cfg := config{port: "8080", logLevel: slog.LevelInfo}

	if p := os.Getenv("PORT"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return config{}, fmt.Errorf("invalid PORT %q", p)
		}
		cfg.port = p
	}
	if l := os.Getenv("LOG_LEVEL"); l != "" {
		if err := cfg.logLevel.UnmarshalText([]byte(l)); err != nil {
			return config{}, fmt.Errorf("invalid LOG_LEVEL %q: %w", l, err)
		}
	}
	return cfg, nil
}

func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.logLevel}))

	srv := &http.Server{
		Addr:              ":" + cfg.port,
		Handler:           api.NewHandler(allocator.New(), logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	// ctx is cancelled on Ctrl-C (SIGINT) or on SIGTERM, which is what
	// Kubernetes sends before killing a pod.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Buffered so the goroutine can always send and exit, even after run
	// has stopped listening on the channel.
	serveErr := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", srv.Addr, "logLevel", cfg.logLevel.String())
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}

	// Restore default signal handling, so a second Ctrl-C exits at once.
	stop()
	logger.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// ListenAndServe then returns http.ErrServerClosed, which is expected.
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	logger.Info("stopped")
	return nil
}
