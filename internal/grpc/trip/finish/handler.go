package finish

import (
	"context"
	"log/slog"
	"time"

	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/domainerror"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/convert"
)

// Handler serves the FinishTrip RPC.
type Handler struct {
	usecase usecase
	log     *slog.Logger
	timeout time.Duration
}

// New constructs a handler for trip completion requests.
func New(usecase usecase, log *slog.Logger, timeout time.Duration) *Handler {
	return &Handler{usecase: usecase, log: log, timeout: timeout}
}

// Handle completes a trip by ID and returns the updated trip.
func (h *Handler) Handle(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	id, err := convert.ParseID("trip_id", req.GetTripId())
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}

	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	value, err := h.usecase.Execute(ctx, id)
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}
	h.log.InfoContext(ctx, "trip completed", slog.String("trip_id", value.ID.String()))
	return convert.Trip(value), nil
}
