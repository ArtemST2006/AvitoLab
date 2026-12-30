package domainerror

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
)

// Status maps an application error to a gRPC status and logs unexpected errors.
func Status(ctx context.Context, log *slog.Logger, err error) error {
	var validation *trip.ValidationError
	switch {
	case errors.As(err, &validation):
		return status.Error(codes.InvalidArgument, validation.Error())
	case errors.Is(err, trip.ErrTripNotFound):
		return status.Error(codes.NotFound, trip.ErrTripNotFound.Error())
	case errors.Is(err, trip.ErrTripCompleted):
		return status.Error(codes.FailedPrecondition, trip.ErrTripCompleted.Error())
	case errors.Is(err, trip.ErrDriverBusy):
		return status.Error(codes.AlreadyExists, trip.ErrDriverBusy.Error())
	default:
		log.ErrorContext(ctx, "gRPC use case failed", slog.Any("error", err))
		return status.Error(codes.Internal, "internal server error")
	}
}
