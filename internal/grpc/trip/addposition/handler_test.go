package addposition_test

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
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/addposition"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

func TestAddPosition(t *testing.T) {
	value := model.Position{
		ID: 7, TripID: uuid.New(), Coordinates: model.Coordinates{Latitude: 50, Longitude: 20},
		RecordedAt: time.Date(2026, time.August, 24, 12, 0, 0, 0, time.UTC),
	}
	want := &tripv1.Position{
		Id: 7, TripId: value.TripID.String(), Coordinates: &tripv1.Coordinates{Latitude: 50, Longitude: 20},
		RecordedAt: timestamppb.New(value.RecordedAt),
	}
	request := &tripv1.AddPositionRequest{
		TripId: want.GetTripId(), Coordinates: want.GetCoordinates(), RecordedAt: want.GetRecordedAt(),
	}
	input := model.SavePositionInput{
		TripID: value.TripID, Coordinates: value.Coordinates, RecordedAt: value.RecordedAt,
	}
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "success", code: codes.OK},
		{name: "validation", err: &trip.ValidationError{Field: "coordinates", Reason: "invalid"}, code: codes.InvalidArgument},
		{name: "not found", err: trip.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", err: trip.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "busy driver", err: trip.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "internal", err: errors.New("private error"), code: codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			uc, queue, metrics := NewMockusecase(ctrl), NewMockpositionQueue(ctrl), NewMockpositionMetrics(ctrl)
			save := uc.EXPECT().Execute(gomock.Any(), input).Return(value, tt.err)
			if tt.err == nil {
				gomock.InOrder(save, queue.EXPECT().Cancel(value.TripID), metrics.EXPECT().Saved(gomock.Any()))
			}
			handler := addposition.New(uc, queue, metrics, slog.New(slog.DiscardHandler), time.Second)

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

func TestAddPositionValidation(t *testing.T) {
	ctrl := gomock.NewController(t)
	handler := addposition.New(NewMockusecase(ctrl), NewMockpositionQueue(ctrl), NewMockpositionMetrics(ctrl),
		slog.New(slog.DiscardHandler), time.Second)
	id := uuid.NewString()
	tests := []struct {
		name       string
		recordedAt *timestamppb.Timestamp
	}{
		{name: "missing recorded_at"},
		{name: "recorded_at in the future", recordedAt: timestamppb.New(time.Now().Add(2 * time.Minute))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := handler.Handle(t.Context(), &tripv1.AddPositionRequest{
				TripId: id, Coordinates: &tripv1.Coordinates{}, RecordedAt: tt.recordedAt,
			})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}
