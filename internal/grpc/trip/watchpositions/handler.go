package watchpositions

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc/status"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/domainerror"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/convert"
	"github.com/ArtemST2006/AvitoLab/internal/infra/positionstream"
)

// Handler streams newly saved positions.
type Handler struct {
	get     tripGetter
	hub     *positionstream.Hub
	log     *slog.Logger
	timeout time.Duration
}

// New creates the stream handler.
func New(get tripGetter, hub *positionstream.Hub, log *slog.Logger, timeout time.Duration) *Handler {
	return &Handler{get: get, hub: hub, log: log, timeout: timeout}
}

// Handle streams points until the subscription or RPC ends.
func (h *Handler) Handle(req *tripv1.WatchTripPositionsRequest, stream tripv1.TripService_WatchTripPositionsServer) error {
	ctx := stream.Context()
	id, err := convert.ParseID("trip_id", req.GetTripId())
	if err != nil {
		return domainerror.Status(ctx, h.log, err)
	}

	points, done, unsubscribe := h.hub.Subscribe(id)
	defer unsubscribe()

	queryCtx, cancel := context.WithTimeout(ctx, h.timeout)
	current, err := h.get.Execute(queryCtx, id)
	cancel()
	if err != nil {
		return domainerror.Status(ctx, h.log, err)
	}
	if current.Status == trip.StatusCompleted {
		return domainerror.Status(ctx, h.log, trip.ErrTripCompleted)
	}

	sendErrors := make(chan error, 1)
	go func() {
		for {
			select {
			case <-done:
				return
			case point := <-points:
				if sendErr := stream.Send(convert.Position(point)); sendErr != nil {
					sendErrors <- sendErr
					return
				}
			}
		}
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return status.FromContextError(ctx.Err()).Err()
	case sendErr := <-sendErrors:
		return sendErr
	}
}
