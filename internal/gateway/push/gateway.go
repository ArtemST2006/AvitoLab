package push

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pushv1 "github.com/ArtemST2006/AvitoLab/internal/generated/push/v1"
)

// Gateway sends position requests to Push Service using one reusable gRPC client.
type Gateway struct {
	conn     *grpc.ClientConn
	client   pushv1.PushServiceClient
	timeout  time.Duration
	duration metric.Float64Histogram
}

// New creates the Push Service client for the lab's plaintext gRPC endpoint.
func New(address string, timeout time.Duration) (*Gateway, error) {
	if strings.TrimSpace(address) == "" {
		return nil, fmt.Errorf("PUSH_GRPC_ADDR must be set")
	}

	if timeout <= 0 {
		return nil, fmt.Errorf("push request timeout must be positive")
	}

	duration, err := otel.Meter("tripgo/grpc").Float64Histogram("rpc.client.duration",
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5),
	)
	if err != nil {
		return nil, fmt.Errorf("create push duration histogram: %w", err)
	}

	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("create push gRPC client: %w", err)
	}
	return &Gateway{
		conn: conn, client: pushv1.NewPushServiceClient(conn),
		timeout: timeout, duration: duration,
	}, nil
}

// RequestPosition asks Push Service to request the driver's position for a trip.
func (g *Gateway) RequestPosition(ctx context.Context, driverID, tripID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	ctx, span := otel.Tracer("tripgo/grpc").Start(
		ctx, pushv1.PushService_SendPush_FullMethodName, trace.WithSpanKind(trace.SpanKindClient),
	)
	defer span.End()

	headers := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, headers)
	md, ok := metadata.FromOutgoingContext(ctx)
	if !ok {
		md = metadata.MD{}
	}
	for key, value := range headers {
		md.Set(key, value)
	}
	ctx = metadata.NewOutgoingContext(ctx, md)

	started := time.Now()
	_, err := g.client.SendPush(ctx, &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data:        map[string]string{"trip_id": tripID.String()},
	})

	code := status.Code(err)
	g.duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(
		attribute.String("rpc.method", "SendPush"),
		attribute.Int("rpc.grpc.status_code", int(code)),
	))
	span.SetAttributes(attribute.Int("rpc.grpc.status_code", int(code)))
	if err != nil {
		span.SetStatus(otelcodes.Error, code.String())
		return fmt.Errorf("send push: %w", err)
	}
	return nil
}

// Close releases the gRPC client connection.
func (g *Gateway) Close() {
	_ = g.conn.Close()
}
