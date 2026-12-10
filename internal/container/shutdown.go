package container

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Shutdown drains the servers and releases resources within a shared budget.
func (a *App) Shutdown(ctx context.Context, timeout time.Duration) error {
	shutdownCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Reserve part of the budget to close resources if a server needs a forced stop.
	drainCtx, cancelDrain := context.WithTimeout(shutdownCtx, timeout-timeout/5)
	defer cancelDrain()

	a.stopPositionStreams()
	a.GRPCHealth.Shutdown()
	grpcStopped := make(chan struct{})
	go func() {
		defer close(grpcStopped)
		a.GRPCServer.GracefulStop()
	}()

	var httpErr error
	if err := a.Server.Shutdown(drainCtx); err != nil {
		httpErr = errors.Join(fmt.Errorf("shut down HTTP server: %w", err), a.Server.Close())
	}

	var grpcErr error
	select {
	case <-grpcStopped:
	case <-drainCtx.Done():
		grpcErr = fmt.Errorf("shut down gRPC server: %w", drainCtx.Err())
		go a.GRPCServer.Stop()
	}

	closeErr := a.close(shutdownCtx)
	select {
	case <-grpcStopped:
	case <-shutdownCtx.Done():
		grpcErr = errors.Join(grpcErr, fmt.Errorf("wait for gRPC server: %w", shutdownCtx.Err()))
	}
	return errors.Join(httpErr, grpcErr, closeErr)
}
