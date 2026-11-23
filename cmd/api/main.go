// Command api serves the merchant gRPC API and the HTTP webhook/health
// endpoints until it receives SIGINT or SIGTERM.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/OksanaChebotarova/PayFlow/internal/config"
	"github.com/OksanaChebotarova/PayFlow/internal/grpcapi"
	"github.com/OksanaChebotarova/PayFlow/internal/httpapi"
	"github.com/OksanaChebotarova/PayFlow/internal/merchant"
	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/platform/postgres"
	"github.com/OksanaChebotarova/PayFlow/internal/webhook"
)

const shutdownTimeout = 10 * time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("api stopped with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadAPI(os.Getenv)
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

	var lc net.ListenConfig
	grpcLis, err := lc.Listen(ctx, "tcp", cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("listen grpc %s: %w", cfg.GRPCAddr, err)
	}
	payments := payment.NewService(payment.NewRepository(pool), logger)
	grpcSrv := grpcapi.NewServer(grpcapi.Deps{
		Merchants: merchant.NewRepository(pool),
		Payments:  payments,
	})
	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewRouter(webhook.NewService(payments, logger)),
		ReadHeaderTimeout: 5 * time.Second,
	}

	logger.Info("api started", "grpc_addr", cfg.GRPCAddr, "http_addr", cfg.HTTPAddr)

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if err := grpcSrv.Serve(grpcLis); err != nil {
			return fmt.Errorf("grpc serve: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http serve: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		<-gctx.Done()
		logger.Info("api shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		grpcSrv.GracefulStop()
		return httpSrv.Shutdown(shutdownCtx)
	})
	if err := g.Wait(); err != nil {
		return err
	}
	logger.Info("api stopped")
	return nil
}
