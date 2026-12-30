package positions

import (
	"context"
	"time"

	"github.com/ArtemST2006/AvitoLab/internal/model"
)

// EnqueueResult describes the outcome of submitting a position request.
type EnqueueResult string

const (
	// Queued means the request was accepted.
	Queued EnqueueResult = "queued"
	// Duplicate means the trip already has a pending request.
	Duplicate EnqueueResult = "duplicate"
	// Dropped means the queue was full or closed.
	Dropped EnqueueResult = "dropped"
)

type staleTripRepository interface {
	ListStale(context.Context, time.Duration) ([]model.StaleTrip, error)
}

// TryEnqueue обязан вернуть результат сразу, без ожидания свободного места.
type enqueuer interface {
	TryEnqueue(context.Context, model.StaleTrip) EnqueueResult
}

type staleCheckMetrics interface {
	Record(context.Context, string)
}

type requestMetrics interface {
	Cancelled(context.Context)
	Request(context.Context, string, time.Duration)
}
