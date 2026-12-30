package finish_test

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/finish"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

func TestFinishTrip(t *testing.T) {
	finishedAt := time.Date(2026, time.August, 24, 12, 0, 0, 0, time.UTC)
	value := model.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(),
		Price: 120, Status: trip.StatusCompleted, StartedAt: finishedAt.Add(-time.Minute), FinishedAt: &finishedAt,
	}
	want := &tripv1.Trip{
		Id: value.ID.String(), UserId: value.UserID.String(), DriverId: value.DriverID.String(),
		StartPoint: &tripv1.Coordinates{}, EndPoint: &tripv1.Coordinates{},
		Price: 120, Status: tripv1.TripStatus_TRIP_STATUS_COMPLETED,
		StartedAt: timestamppb.New(value.StartedAt), FinishedAt: timestamppb.New(finishedAt),
	}
	request := &tripv1.FinishTripRequest{TripId: value.ID.String()}
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "success", code: codes.OK},
		{name: "validation", err: &trip.ValidationError{Field: "trip_id", Reason: "invalid"}, code: codes.InvalidArgument},
		{name: "not found", err: trip.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", err: trip.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "busy driver", err: trip.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "internal", err: errors.New("private error"), code: codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecase(gomock.NewController(t))
			uc.EXPECT().Execute(gomock.Any(), value.ID).Return(value, tt.err)
			handler := finish.New(uc, slog.New(slog.DiscardHandler), time.Second)

			response, err := handler.Handle(t.Context(), request)
			require.Equal(t, tt.code, status.Code(err))
			if tt.err == nil {
				require.Truef(t, proto.Equal(want, response), "want %v, got %v", want, response)
			}
			if tt.code == codes.Internal {
				require.Equal(t, "internal server error", status.Convert(err).Message())
			}
		})
	}
}

func TestFinishTripWithInvalidID(t *testing.T) {
	uc := NewMockusecase(gomock.NewController(t))
	handler := finish.New(uc, slog.New(slog.DiscardHandler), time.Second)

	_, err := handler.Handle(t.Context(), &tripv1.FinishTripRequest{TripId: "bad"})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
