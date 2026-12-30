package positions

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type positionRequester interface {
	RequestPosition(context.Context, uuid.UUID, uuid.UUID) error
}

// Pool runs workers that send queued position requests.
type Pool struct {
	queue     *Queue
	requester positionRequester
	metrics   requestMetrics
	log       *slog.Logger
	workers   int
	timeout   time.Duration

	active atomic.Int64
	wg     sync.WaitGroup
	done   chan struct{}
}

// NewPool configures the number of workers and the timeout for each request.
func NewPool(queue *Queue, requester positionRequester, metrics requestMetrics, log *slog.Logger, workers int, timeout time.Duration) *Pool {
	return &Pool{
		queue:     queue,
		requester: requester,
		metrics:   metrics,
		log:       log,
		workers:   workers,
		timeout:   timeout,
		done:      make(chan struct{}),
	}
}

// Start launches the workers with ctx controlling their lifetime.
func (p *Pool) Start(ctx context.Context) {
	for i := 0; i < p.workers; i++ {
		p.wg.Add(1)
		go p.runWorker(ctx, i)
	}

	go func() {
		p.wg.Wait()
		close(p.done)
	}()
}

func (p *Pool) runWorker(ctx context.Context, number int) {
	defer p.wg.Done()

	p.log.InfoContext(ctx, "position worker started", slog.Int("worker", number))
	defer p.log.Info("position worker stopped", slog.Int("worker", number))

	for {
		select {
		case <-ctx.Done():
			return
		case task, ok := <-p.queue.jobs:
			if !ok {
				return
			}
			p.process(ctx, task)
		}
	}
}

func (p *Pool) process(ctx context.Context, task queuedTrip) {
	defer p.queue.finish(task)

	if ctx.Err() != nil {
		return
	}
	if !p.queue.isCurrent(task) {
		p.metrics.Cancelled(ctx)
		return
	}

	var options []trace.SpanStartOption
	if task.scanSpan.IsValid() {
		options = append(options, trace.WithLinks(trace.Link{SpanContext: task.scanSpan}))
	}
	ctx, span := otel.Tracer("tripgo/positions").Start(ctx, "positions.request", options...)
	defer span.End()

	p.active.Add(1)
	defer p.active.Add(-1)

	requestCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	started := time.Now()
	result := "success"
	defer func() {
		if value := recover(); value != nil {
			result = "error"
			span.RecordError(errors.New("position request panic"))
			span.SetStatus(codes.Error, "panic")
			p.log.ErrorContext(requestCtx, "position request panic",
				slog.String("trip_id", task.trip.TripID.String()),
				slog.Any("panic", value),
				slog.String("stack", string(debug.Stack())))
		}
		p.metrics.Request(ctx, result, time.Since(started))
	}()

	if err := p.requester.RequestPosition(requestCtx, task.trip.DriverID, task.trip.TripID); err != nil {
		result = "error"
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		p.log.WarnContext(requestCtx, "request position failed",
			slog.String("trip_id", task.trip.TripID.String()),
			slog.Any("error", err))
	}
}

// Wait waits for all workers to exit or for ctx to end.
func (p *Pool) Wait(ctx context.Context) error {
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ActiveWorkers returns the number of workers processing position requests.
func (p *Pool) ActiveWorkers() int64 {
	return p.active.Load()
}
