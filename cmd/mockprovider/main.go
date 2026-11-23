// Command mockprovider runs the fake payment provider HTTP server until it
// receives SIGINT or SIGTERM.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/OksanaChebotarova/PayFlow/internal/config"
	"github.com/OksanaChebotarova/PayFlow/internal/mockprovider"
)

const shutdownTimeout = 10 * time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("mockprovider stopped with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadMockProvider(os.Getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mode, ok := mockprovider.ParseMode(cfg.Mode)
	if !ok {
		return fmt.Errorf("mockprovider: unknown mode %q", cfg.Mode)
	}
	state := mockprovider.NewState(mode, time.Now)
	notifier := mockprovider.NewNotifier(state, cfg.NotifyURL, nil)

	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: mockprovider.NewRouter(state, notifier), ReadHeaderTimeout: 5 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	logger.Info("mockprovider started", "http_addr", cfg.HTTPAddr, "mode", cfg.Mode, "notify_url", cfg.NotifyURL)

	select {
	case err := <-errc:
		return fmt.Errorf("http serve: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	logger.Info("mockprovider stopped")
	return nil
}
