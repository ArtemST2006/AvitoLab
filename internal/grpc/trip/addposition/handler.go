package addposition

import (
	"context"
	"log/slog"
	"time"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/domainerror"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/convert"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

// Handler serves the AddPosition RPC.
type Handler struct {
	usecase usecase
	queue   positionQueue
	metrics positionMetrics
	log     *slog.Logger
	timeout time.Duration
}

// New constructs a handler with the queue and metrics used after saving a position.
func New(usecase usecase, queue positionQueue, metrics positionMetrics, log *slog.Logger, timeout time.Duration) *Handler {
	return &Handler{usecase: usecase, queue: queue, metrics: metrics, log: log, timeout: timeout}
}

// Handle saves a reported position and cancels any queued position request for the trip.
func (h *Handler) Handle(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	input, err := positionInput(req)
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}

	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	value, err := h.usecase.Execute(ctx, input)
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}
	h.queue.Cancel(value.TripID)
	h.metrics.Saved(ctx)
	return convert.Position(value), nil
}

func positionInput(req *tripv1.AddPositionRequest) (model.SavePositionInput, error) {
	id, err := convert.ParseID("trip_id", req.GetTripId())
	if err != nil {
		return model.SavePositionInput{}, err
	}
	point, err := convert.ParseCoordinates("coordinates", req.GetCoordinates())
	if err != nil {
		return model.SavePositionInput{}, err
	}
	recordedAt, err := convert.ParseTime("recorded_at", req.GetRecordedAt())
	if err != nil {
		return model.SavePositionInput{}, err
	}
	if recordedAt == nil {
		return model.SavePositionInput{}, &trip.ValidationError{Field: "recorded_at", Reason: "is required"}
	}
	if err := trip.ValidatePosition(trip.Coordinates(point), *recordedAt, time.Now()); err != nil {
		return model.SavePositionInput{}, err
	}
	return model.SavePositionInput{TripID: id, Coordinates: point, RecordedAt: *recordedAt}, nil
}
