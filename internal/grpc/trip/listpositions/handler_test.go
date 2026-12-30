package listpositions_test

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
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/listpositions"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

func TestListPositions(t *testing.T) {
	id := uuid.New()
	route := routeFixture(id)
	request := &tripv1.ListPositionsRequest{
		TripId: id.String(), From: timestamppb.New(route[1].RecordedAt), To: timestamppb.New(route[2].RecordedAt), Limit: 1,
	}
	want := &tripv1.ListPositionsResponse{
		Positions: []*tripv1.Position{{
			Id: 7, TripId: id.String(), Coordinates: &tripv1.Coordinates{Latitude: 50, Longitude: 20},
			RecordedAt: timestamppb.New(route[1].RecordedAt),
		}},
	}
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
			uc.EXPECT().Execute(gomock.Any(), id).Return(route, tt.err)
			handler := listpositions.New(uc, slog.New(slog.DiscardHandler), time.Second)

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

func TestListPositionsFilters(t *testing.T) {
	id := uuid.New()
	route := routeFixture(id)
	from, to := timestamppb.New(route[1].RecordedAt), timestamppb.New(route[2].RecordedAt)
	tests := []struct {
		name string
		from *timestamppb.Timestamp
		to   *timestamppb.Timestamp
		want []int64
	}{
		{name: "all positions", want: []int64{6, 7, 8, 9}},
		{name: "from is inclusive", from: from, want: []int64{7, 8, 9}},
		{name: "to is inclusive", to: to, want: []int64{6, 7, 8}},
		{name: "both bounds", from: from, to: to, want: []int64{7, 8}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecase(gomock.NewController(t))
			uc.EXPECT().Execute(gomock.Any(), id).Return(route, nil)
			handler := listpositions.New(uc, slog.New(slog.DiscardHandler), time.Second)

			response, err := handler.Handle(t.Context(), &tripv1.ListPositionsRequest{
				TripId: id.String(), From: tt.from, To: tt.to,
			})
			require.NoError(t, err)
			ids := make([]int64, 0, len(response.GetPositions()))
			for _, position := range response.GetPositions() {
				ids = append(ids, position.GetId())
			}
			require.Equal(t, tt.want, ids)
		})
	}
}

func TestListPositionsValidation(t *testing.T) {
	id := uuid.NewString()
	now := time.Now()
	tests := []struct {
		name    string
		request *tripv1.ListPositionsRequest
	}{
		{name: "invalid timestamp", request: &tripv1.ListPositionsRequest{
			TripId: id, From: &timestamppb.Timestamp{Nanos: -1},
		}},
		{name: "negative limit", request: &tripv1.ListPositionsRequest{TripId: id, Limit: -1}},
		{name: "reversed bounds", request: &tripv1.ListPositionsRequest{
			TripId: id, From: timestamppb.New(now.Add(time.Minute)), To: timestamppb.New(now),
		}},
	}
	uc := NewMockusecase(gomock.NewController(t))
	handler := listpositions.New(uc, slog.New(slog.DiscardHandler), time.Second)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := handler.Handle(t.Context(), tt.request)
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}

func routeFixture(id uuid.UUID) []model.Position {
	from := time.Date(2026, time.August, 24, 12, 0, 0, 0, time.UTC)
	to := from.Add(time.Minute)
	point := model.Coordinates{Latitude: 50, Longitude: 20}
	return []model.Position{
		{ID: 6, TripID: id, Coordinates: point, RecordedAt: from.Add(-time.Second)},
		{ID: 7, TripID: id, Coordinates: point, RecordedAt: from},
		{ID: 8, TripID: id, Coordinates: point, RecordedAt: to},
		{ID: 9, TripID: id, Coordinates: point, RecordedAt: to.Add(time.Second)},
	}
}
