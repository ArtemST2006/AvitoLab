package listpositions

import (
	"context"
	"log/slog"
	"time"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/domainerror"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/convert"
)

// Handler serves the ListPositions RPC.
type Handler struct {
	usecase usecase
	log     *slog.Logger
	timeout time.Duration
}

// New constructs a handler for listing trip positions.
func New(usecase usecase, log *slog.Logger, timeout time.Duration) *Handler {
	return &Handler{usecase: usecase, log: log, timeout: timeout}
}

// Handle returns route positions in order, applying the requested time range and limit.
func (h *Handler) Handle(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	id, err := convert.ParseID("trip_id", req.GetTripId())
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}
	from, err := convert.ParseTime("from", req.GetFrom())
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}
	to, err := convert.ParseTime("to", req.GetTo())
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}
	limit := int(req.GetLimit())
	if limit < 0 {
		return nil, domainerror.Status(ctx, h.log, &trip.ValidationError{Field: "limit", Reason: "must be non-negative"})
	}
	if from != nil && to != nil && to.Before(*from) {
		return nil, domainerror.Status(ctx, h.log, &trip.ValidationError{Field: "to", Reason: "must be at or after from"})
	}

	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	points, err := h.usecase.Execute(ctx, id)
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}
	capacity := len(points)
	if limit > 0 {
		capacity = min(capacity, limit)
	}
	response := &tripv1.ListPositionsResponse{Positions: make([]*tripv1.Position, 0, capacity)}
	for _, point := range points {
		if (from != nil && point.RecordedAt.Before(*from)) || (to != nil && point.RecordedAt.After(*to)) {
			continue
		}
		response.Positions = append(response.Positions, convert.Position(point))
		if limit > 0 && len(response.Positions) == limit {
			break
		}
	}
	return response, nil
}
