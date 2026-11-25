// Command mockprovider runs the fake payment provider HTTP server until it
// receives SIGINT or SIGTERM.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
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

	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("mockprovider: listen: %w", err)
	}
	logger.Info("mockprovider started", "http_addr", cfg.HTTPAddr, "mode", cfg.Mode, "notify_url", cfg.NotifyURL)
	if err := mockprovider.Serve(ctx, ln, mockprovider.NewRouter(state, notifier), shutdownTimeout); err != nil {
		return err
	}
	logger.Info("mockprovider stopped")
	return nil
}
