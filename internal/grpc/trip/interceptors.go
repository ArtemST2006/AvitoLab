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

// UnaryInterceptors builds the middleware chain for unary RPCs.
func UnaryInterceptors(log *slog.Logger) (grpc.ServerOption, error) {
	duration, err := otel.Meter("tripgo/grpc").Float64Histogram("rpc.server.duration",
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5),
	)
	if err != nil {
		return nil, err
	}

	return grpc.ChainUnaryInterceptor(
		traceRPC,
		logRPC(log),
		measureRPC(duration),
		recoverRPC(log),
	), nil
}

func traceRPC(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	propagator := otel.GetTextMapPropagator()
	headers := propagation.MapCarrier{}
	for _, key := range propagator.Fields() {
		if values := md.Get(key); len(values) > 0 {
			headers[key] = values[0]
		}
	}
	ctx = propagator.Extract(ctx, headers)

	ctx, span := otel.Tracer("tripgo/grpc").Start(ctx, info.FullMethod, trace.WithSpanKind(trace.SpanKindServer))
	defer span.End()

	response, err := next(ctx, req)
	code := status.Code(err)
	span.SetAttributes(attribute.Int("rpc.grpc.status_code", int(code)))
	if code == codes.Internal {
		span.SetStatus(otelcodes.Error, code.String())
	}
	return response, err
}

func logRPC(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		started := time.Now()
		response, err := next(ctx, req)
		log.InfoContext(ctx, "gRPC request",
			slog.String("method", info.FullMethod),
			slog.String("grpc_code", status.Code(err).String()),
			slog.Duration("duration", time.Since(started)),
		)
		return response, err
	}
}

func measureRPC(duration metric.Float64Histogram) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		started := time.Now()
		response, err := next(ctx, req)
		duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(
			attribute.String("rpc.method", path.Base(info.FullMethod)),
			attribute.Int("rpc.grpc.status_code", int(status.Code(err))),
		))
		return response, err
	}
}

func recoverRPC(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (response any, err error) {
		defer func() {
			if failure := recover(); failure != nil {
				log.ErrorContext(ctx, "gRPC panic",
					slog.String("method", info.FullMethod),
					slog.Any("panic", failure),
					slog.String("stack", string(debug.Stack())),
				)
				err = status.Error(codes.Internal, "internal server error")
			}
		}()
		return next(ctx, req)
	}
}
