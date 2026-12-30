package create_test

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
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/create"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

func TestCreateTrip(t *testing.T) {
	value := model.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(),
		StartPoint: model.Coordinates{Latitude: 50, Longitude: 20},
		EndPoint:   model.Coordinates{Latitude: 51, Longitude: 21},
		Price:      120, Status: trip.StatusActive,
		StartedAt: time.Date(2026, time.August, 24, 12, 0, 0, 0, time.UTC),
	}
	want := &tripv1.Trip{
		Id: value.ID.String(), UserId: value.UserID.String(), DriverId: value.DriverID.String(),
		StartPoint: &tripv1.Coordinates{Latitude: 50, Longitude: 20},
		EndPoint:   &tripv1.Coordinates{Latitude: 51, Longitude: 21},
		Price:      120, Status: tripv1.TripStatus_TRIP_STATUS_ACTIVE,
		StartedAt: timestamppb.New(value.StartedAt),
	}
	request := &tripv1.CreateTripRequest{
		UserId: want.GetUserId(), DriverId: want.GetDriverId(),
		StartPoint: want.GetStartPoint(), EndPoint: want.GetEndPoint(), Price: want.GetPrice(),
	}
	input := model.CreateTripInput{Data: model.TripData{
		UserID: value.UserID, DriverID: value.DriverID, StartPoint: value.StartPoint,
		EndPoint: value.EndPoint, Price: value.Price,
	}}
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "success", code: codes.OK},
		{name: "validation", err: &trip.ValidationError{Field: "price", Reason: "invalid"}, code: codes.InvalidArgument},
		{name: "not found", err: trip.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", err: trip.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "busy driver", err: trip.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "internal", err: errors.New("private error"), code: codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecase(gomock.NewController(t))
			uc.EXPECT().Execute(gomock.Any(), input).Return(model.CreateTripResult{Trip: value}, tt.err)
			handler := create.New(uc, slog.New(slog.DiscardHandler), time.Second)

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

func TestCreateTripWithoutStartPoint(t *testing.T) {
	uc := NewMockusecase(gomock.NewController(t))
	handler := create.New(uc, slog.New(slog.DiscardHandler), time.Second)

	_, err := handler.Handle(t.Context(), &tripv1.CreateTripRequest{
		UserId: uuid.NewString(), DriverId: uuid.NewString(), EndPoint: &tripv1.Coordinates{},
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
