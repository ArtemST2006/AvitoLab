package container

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/test/bufconn"

	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip"
)

func TestShutdownClosesResourcesWhenHealthWatchIsOpen(t *testing.T) {
	server, health := trip.NewServer(trip.Handlers{})
	listener := bufconn.Listen(1 << 20)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///shutdown-test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	watch, err := healthv1.NewHealthClient(conn).Watch(ctx, &healthv1.HealthCheckRequest{})
	require.NoError(t, err)
	state, err := watch.Recv()
	require.NoError(t, err)
	require.Equal(t, healthv1.HealthCheckResponse_SERVING, state.GetStatus())

	streamsStopped, resourcesClosed := false, false
	app := &App{
		Server: new(http.Server), GRPCServer: server, GRPCHealth: health,
		stopPositionStreams: func() { streamsStopped = true },
		close: func(ctx context.Context) error {
			require.True(t, streamsStopped)
			require.NoError(t, ctx.Err(), "cleanup should still have time left")
			resourcesClosed = true
			return nil
		},
	}

	err = app.Shutdown(ctx, time.Second)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.True(t, resourcesClosed)
	// Any last health update can be buffered. The following Recv must see the closed stream.
	if _, err = watch.Recv(); err == nil {
		_, err = watch.Recv()
	}
	require.Error(t, err)
	require.NoError(t, ctx.Err(), "the server should close the RPC before its client deadline")
}
