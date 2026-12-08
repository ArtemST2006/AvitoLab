package push

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pushv1 "github.com/ArtemST2006/AvitoLab/internal/generated/push/v1"
)

type pushStub struct {
	pushv1.UnimplementedPushServiceServer
	send func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error)
}

func (s pushStub) SendPush(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
	return s.send(ctx, req)
}

func startGateway(t *testing.T, stub pushStub, timeout time.Duration) *Gateway {
	t.Helper()
	var cfg net.ListenConfig
	listener, err := cfg.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	pushv1.RegisterPushServiceServer(server, stub)
	t.Cleanup(server.GracefulStop)
	go func() { _ = server.Serve(listener) }()

	gateway, err := New(listener.Addr().String(), timeout)
	require.NoError(t, err)
	t.Cleanup(gateway.Close)
	return gateway
}

func TestGatewayRequestPosition(t *testing.T) {
	for _, code := range []codes.Code{codes.OK, codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted} {
		t.Run(code.String(), func(t *testing.T) {
			received := make(chan *pushv1.SendPushRequest, 1)
			gateway := startGateway(t, pushStub{
				send: func(_ context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
					received <- req
					return &pushv1.SendPushResponse{}, status.Error(code, "test response")
				},
			}, time.Second)

			driverID, tripID := uuid.New(), uuid.New()
			err := gateway.RequestPosition(t.Context(), driverID, tripID)
			require.Equal(t, code, status.Code(err))
			select {
			case req := <-received:
				require.Equal(t, driverID.String(), req.GetRecipientId())
				require.Equal(t, pushv1.PushKind_PUSH_KIND_REQUEST_POSITION, req.GetKind())
				require.Equal(t, tripID.String(), req.GetData()["trip_id"])
				_, parseErr := uuid.Parse(req.GetRequestId())
				require.NoError(t, parseErr)
			default:
				t.Fatal("Push Service did not receive SendPush")
			}
		})
	}
}

func TestGatewayRequestTimeout(t *testing.T) {
	gateway := startGateway(t, pushStub{
		send: func(ctx context.Context, _ *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
			<-ctx.Done()
			return nil, status.Error(codes.DeadlineExceeded, "test deadline")
		},
	}, 50*time.Millisecond)

	err := gateway.RequestPosition(t.Context(), uuid.New(), uuid.New())
	require.Equal(t, codes.DeadlineExceeded, status.Code(err))
}
