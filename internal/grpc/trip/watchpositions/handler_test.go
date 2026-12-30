package watchpositions_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"

	domain "github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	grpcTrip "github.com/ArtemST2006/AvitoLab/internal/grpc/trip"
	grpcFinish "github.com/ArtemST2006/AvitoLab/internal/grpc/trip/finish"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/watchpositions"
	"github.com/ArtemST2006/AvitoLab/internal/infra/positionstream"
	"github.com/ArtemST2006/AvitoLab/internal/model"
	"github.com/ArtemST2006/AvitoLab/internal/usecase/trip/finish"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestWatchTripPositionsSendsPointToBothSubscribers(t *testing.T) {
	hub := positionstream.New()
	client, ready := startServer(t, hub, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	tripID := uuid.New()
	first := subscribe(t, ctx, client, ready, tripID)
	second := subscribe(t, ctx, client, ready, tripID)
	point := model.Position{
		ID: 1, TripID: tripID, RecordedAt: time.Now().UTC(),
		Coordinates: model.Coordinates{Latitude: 55.75, Longitude: 37.62},
	}
	hub.Publish(point)

	for _, stream := range []tripv1.TripService_WatchTripPositionsClient{first, second} {
		got, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, point.ID, got.GetId())
		require.Equal(t, tripID.String(), got.GetTripId())
		require.Equal(t, point.Coordinates.Latitude, got.GetCoordinates().GetLatitude())
		require.Equal(t, point.Coordinates.Longitude, got.GetCoordinates().GetLongitude())
		require.Equal(t, point.RecordedAt, got.GetRecordedAt().AsTime())
	}
}

func TestWatchTripPositionsClosesAfterFinishTripCommits(t *testing.T) {
	hub := positionstream.New()
	tripID := uuid.New()
	entity, err := domain.New(tripID, uuid.New(), uuid.New(), domain.Coordinates{}, domain.Coordinates{}, 0, time.Now())
	require.NoError(t, err)

	beforeCommit, commit := make(chan struct{}), make(chan struct{})
	tx := transactionFunc(func(ctx context.Context, run func(context.Context) error) error {
		if runErr := run(ctx); runErr != nil {
			return runErr
		}
		close(beforeCommit)
		select {
		case <-commit:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	finishTrip := finish.New(finishRepo{entity}, tx).WithCompletionCallback(hub.CloseTrip)
	handler := grpcFinish.New(finishTrip, slog.New(slog.DiscardHandler), 5*time.Second)
	client, ready := startServer(t, hub, handler)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stream := subscribe(t, ctx, client, ready, tripID)

	finished := make(chan error, 1)
	go func() {
		_, finishErr := client.FinishTrip(ctx, &tripv1.FinishTripRequest{TripId: tripID.String()})
		finished <- finishErr
	}()
	waitSignal(t, ctx, beforeCommit)

	hub.Publish(model.Position{ID: 1, TripID: tripID, RecordedAt: time.Now().UTC()})
	point, err := stream.Recv()
	require.NoError(t, err, "stream should still be open before commit")
	require.EqualValues(t, 1, point.GetId())

	close(commit)
	require.NoError(t, <-finished)
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
}

func TestWatchTripPositionsClosesOnlySlowSubscriber(t *testing.T) {
	hub := positionstream.New()
	sending, sendExited := make(chan struct{}), make(chan struct{})
	const slowClient = "test-slow"
	client, ready := startServer(t, hub, nil, grpc.StreamInterceptor(
		func(srv any, stream grpc.ServerStream, _ *grpc.StreamServerInfo, next grpc.StreamHandler) error {
			if len(metadata.ValueFromIncomingContext(stream.Context(), slowClient)) != 0 {
				stream = blockedSender{stream, sending, sendExited}
			}
			return next(srv, stream)
		},
	))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	tripID := uuid.New()
	fast := subscribe(t, ctx, client, ready, tripID)
	slowCtx := metadata.AppendToOutgoingContext(ctx, slowClient, "1")
	slow := subscribe(t, slowCtx, client, ready, tripID)

	// Deliver more points than the slow subscriber can buffer.
	for i := int64(1); i <= 32; i++ {
		hub.Publish(model.Position{ID: i, TripID: tripID, RecordedAt: time.Now().UTC()})
		if i == 1 {
			waitSignal(t, ctx, sending)
		}
		point, err := fast.Recv()
		require.NoError(t, err)
		require.Equal(t, i, point.GetId())
	}
	_, err := slow.Recv()
	require.ErrorIs(t, err, io.EOF)
	waitSignal(t, ctx, sendExited)
}

func startServer(t *testing.T, hub *positionstream.Hub, finishHandler *grpcFinish.Handler, options ...grpc.ServerOption) (
	tripv1.TripServiceClient, <-chan struct{},
) {
	t.Helper()
	ready := make(chan struct{}, 2)
	log := slog.New(slog.DiscardHandler)
	handler := watchpositions.New(activeTripGetter{ready}, hub, log, time.Second)
	server, _ := grpcTrip.NewServer(grpcTrip.Handlers{Finish: finishHandler, WatchPositions: handler}, options...)
	listener := bufconn.Listen(1 << 20)
	t.Cleanup(server.Stop)
	go func() { _ = server.Serve(listener) }()

	conn, err := grpc.NewClient("passthrough:///watchpositions",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return tripv1.NewTripServiceClient(conn), ready
}

func subscribe(t *testing.T, ctx context.Context, client tripv1.TripServiceClient, ready <-chan struct{}, id uuid.UUID) tripv1.TripService_WatchTripPositionsClient {
	t.Helper()
	stream, err := client.WatchTripPositions(ctx, &tripv1.WatchTripPositionsRequest{TripId: id.String()})
	require.NoError(t, err)
	waitSignal(t, ctx, ready)
	return stream
}

func waitSignal(t *testing.T, ctx context.Context, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

type activeTripGetter struct{ ready chan<- struct{} }

func (g activeTripGetter) Execute(ctx context.Context, id uuid.UUID) (model.Trip, error) {
	select {
	case g.ready <- struct{}{}:
		return model.Trip{ID: id, Status: domain.StatusActive}, nil
	case <-ctx.Done():
		return model.Trip{}, ctx.Err()
	}
}

type blockedSender struct {
	grpc.ServerStream
	sending, exited chan struct{}
}

func (s blockedSender) SendMsg(any) error {
	close(s.sending)
	<-s.Context().Done()
	close(s.exited)
	return s.Context().Err()
}

type transactionFunc func(context.Context, func(context.Context) error) error

func (f transactionFunc) Do(ctx context.Context, run func(context.Context) error) error {
	return f(ctx, run)
}

type finishRepo struct{ entity *domain.Trip }

func (r finishRepo) GetForUpdate(_ context.Context, id uuid.UUID) (*domain.Trip, error) {
	if id != r.entity.Snapshot().ID {
		return nil, domain.ErrTripNotFound
	}
	return r.entity, nil
}

func (finishRepo) Update(context.Context, *domain.Trip) error { return nil }

func (finishRepo) AppendStatus(context.Context, uuid.UUID, *domain.Status, domain.Status, time.Time) error {
	return nil
}
