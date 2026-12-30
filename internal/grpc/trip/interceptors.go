package trip

import (
	"context"
	"log/slog"
	"path"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// ServerInterceptors instruments unary and streaming RPCs.
func ServerInterceptors(log *slog.Logger) ([]grpc.ServerOption, error) {
	duration, err := otel.Meter("tripgo/grpc").Float64Histogram("rpc.server.duration",
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5),
	)
	if err != nil {
		return nil, err
	}

	middleware := rpcMiddleware{log: log, duration: duration}
	return []grpc.ServerOption{
		grpc.ChainUnaryInterceptor(middleware.unary),
		grpc.ChainStreamInterceptor(middleware.stream),
	}, nil
}

type rpcMiddleware struct {
	log      *slog.Logger
	duration metric.Float64Histogram
}

func (m rpcMiddleware) unary(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (response any, err error) {
	ctx, span := startRPC(ctx, info.FullMethod)
	defer m.finishRPC(ctx, info.FullMethod, time.Now(), span, &err)
	return next(ctx, req)
}

type streamWithContext struct {
	grpc.ServerStream
	ctx context.Context
}

func (s streamWithContext) Context() context.Context { return s.ctx }

func (m rpcMiddleware) stream(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) (err error) {
	ctx, span := startRPC(stream.Context(), info.FullMethod)
	defer m.finishRPC(ctx, info.FullMethod, time.Now(), span, &err)
	return next(srv, streamWithContext{ServerStream: stream, ctx: ctx})
}

func startRPC(ctx context.Context, method string) (context.Context, trace.Span) {
	md, _ := metadata.FromIncomingContext(ctx)
	propagator := otel.GetTextMapPropagator()
	headers := propagation.MapCarrier{}
	for _, key := range propagator.Fields() {
		if values := md.Get(key); len(values) > 0 {
			headers[key] = values[0]
		}
	}
	ctx = propagator.Extract(ctx, headers)
	return otel.Tracer("tripgo/grpc").Start(ctx, method, trace.WithSpanKind(trace.SpanKindServer))
}

func (m rpcMiddleware) finishRPC(ctx context.Context, method string, started time.Time, span trace.Span, err *error) {
	defer span.End()

	if failure := recover(); failure != nil {
		m.log.ErrorContext(ctx, "gRPC panic",
			slog.String("method", method),
			slog.Any("panic", failure),
			slog.String("stack", string(debug.Stack())),
		)
		*err = status.Error(codes.Internal, "internal server error")
	}

	code := status.Code(*err)
	span.SetAttributes(attribute.Int("rpc.grpc.status_code", int(code)))
	if code == codes.Internal {
		span.SetStatus(otelcodes.Error, code.String())
	}

	elapsed := time.Since(started)
	m.duration.Record(ctx, elapsed.Seconds(), metric.WithAttributes(
		attribute.String("rpc.method", path.Base(method)),
		attribute.Int("rpc.grpc.status_code", int(code)),
	))
	m.log.InfoContext(ctx, "gRPC request",
		slog.String("method", method),
		slog.String("grpc_code", code.String()),
		slog.Duration("duration", elapsed),
	)
}
