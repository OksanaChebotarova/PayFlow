// Command worker claims due charge jobs from PostgreSQL and delivers them to
// the provider until it receives SIGINT or SIGTERM.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/OksanaChebotarova/PayFlow/internal/config"
	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/platform/postgres"
	"github.com/OksanaChebotarova/PayFlow/internal/provider"
	"github.com/OksanaChebotarova/PayFlow/internal/worker"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker stopped with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadWorker(os.Getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// NewPool pings, so "worker ready" follows the first successful DB round-trip.
	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	w := worker.New(
		worker.NewRepository(pool),
		provider.NewClient(cfg.ProviderURL, cfg.ProviderTimeout, nil),
		payment.NewService(payment.NewRepository(pool), logger),
		logger,
		worker.Config{PollInterval: cfg.PollInterval, RetryDelay: cfg.RetryDelay},
	)

	logger.Info("worker ready",
		"provider_url", cfg.ProviderURL, "provider_timeout", cfg.ProviderTimeout.String(),
		"poll_interval", cfg.PollInterval.String(), "retry_delay", cfg.RetryDelay.String())
	err = w.Run(ctx)
	logger.Info("worker stopped")
	return err
}
