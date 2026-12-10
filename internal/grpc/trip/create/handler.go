package create

import (
	"context"
	"log/slog"
	"time"

	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/domainerror"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/convert"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

// Handler serves the CreateTrip RPC.
type Handler struct {
	usecase usecase
	log     *slog.Logger
	timeout time.Duration
}

// New constructs a handler for trip creation requests.
func New(usecase usecase, log *slog.Logger, timeout time.Duration) *Handler {
	return &Handler{usecase: usecase, log: log, timeout: timeout}
}

// Handle parses the request and returns the newly created trip.
func (h *Handler) Handle(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	input, err := createInput(req)
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}

	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	result, err := h.usecase.Execute(ctx, input)
	if err != nil {
		return nil, domainerror.Status(ctx, h.log, err)
	}
	if !result.Replayed {
		h.log.InfoContext(ctx, "trip created", slog.String("trip_id", result.Trip.ID.String()))
	}
	return convert.Trip(result.Trip), nil
}

func createInput(req *tripv1.CreateTripRequest) (model.CreateTripInput, error) {
	userID, err := convert.ParseID("user_id", req.GetUserId())
	if err != nil {
		return model.CreateTripInput{}, err
	}
	driverID, err := convert.ParseID("driver_id", req.GetDriverId())
	if err != nil {
		return model.CreateTripInput{}, err
	}
	start, err := convert.ParseCoordinates("start_point", req.GetStartPoint())
	if err != nil {
		return model.CreateTripInput{}, err
	}
	end, err := convert.ParseCoordinates("end_point", req.GetEndPoint())
	if err != nil {
		return model.CreateTripInput{}, err
	}
	return model.CreateTripInput{Data: model.TripData{
		UserID: userID, DriverID: driverID, StartPoint: start, EndPoint: end, Price: req.GetPrice(),
	}}, nil
}
