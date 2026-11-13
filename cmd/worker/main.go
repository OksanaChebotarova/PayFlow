// Command worker claims jobs from PostgreSQL and drives payments through the
// provider until it receives SIGINT or SIGTERM. The job loop arrives with
// roadmap step 2; until then it only holds its database pool and waits.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/OksanaChebotarova/PayFlow/internal/config"
	"github.com/OksanaChebotarova/PayFlow/internal/platform/postgres"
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

	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	logger.Info("worker started")
	<-ctx.Done()
	logger.Info("worker stopped")
	return nil
}
