// Package main starts and stops the Trip Service.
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

	"github.com/ArtemST2006/AvitoLab/internal/config"
	"github.com/ArtemST2006/AvitoLab/internal/container"
)

func main() {
	if err := run(); err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).With(
			slog.String("service", "trip-service"), slog.String("trace_id", ""), slog.String("span_id", ""),
		).
			Error("trip service failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var listenerConfig net.ListenConfig
	grpcListener, err := listenerConfig.Listen(ctx, "tcp", cfg.GRPCAddress)
	if err != nil {
		return fmt.Errorf("listen gRPC: %w", err)
	}
	defer func() { _ = grpcListener.Close() }()

	app, err := container.New(ctx, cfg)
	if err != nil {
		return fmt.Errorf("failed to initialize trip service: %w", err)
	}
	app.Log.Info("starting trip service",
		slog.String("address", app.Server.Addr),
		slog.String("grpc_address", grpcListener.Addr().String()),
	)

	serverErr := make(chan error, 2)
	go func() { serverErr <- app.Server.ListenAndServe() }()
	go func() { serverErr <- app.GRPCServer.Serve(grpcListener) }()

	var serveErr error
	select {
	case <-ctx.Done():
		app.Log.Info("shutdown signal received")
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	app.GRPCHealth.Shutdown()
	grpcStopped := make(chan struct{})
	go func() {
		app.GRPCServer.GracefulStop()
		close(grpcStopped)
	}()

	var shutdownErr error
	if err := app.Server.Shutdown(shutdownCtx); err != nil {
		_ = app.Server.Close()
		shutdownErr = fmt.Errorf("shut down HTTP server: %w", err)
	}

	select {
	case <-grpcStopped:
	case <-shutdownCtx.Done():
		return errors.Join(serveErr, shutdownErr, fmt.Errorf("shut down gRPC server: %w", shutdownCtx.Err()))
	}

	closeErr := app.Close(shutdownCtx)
	if closeErr != nil {
		app.Log.Error("resource shutdown failed", slog.Any("error", closeErr))
	}
	return errors.Join(serveErr, shutdownErr, closeErr)
}
