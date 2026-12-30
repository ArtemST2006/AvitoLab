package watchpositions_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	grpcTrip "github.com/ArtemST2006/AvitoLab/internal/grpc/trip"
	"github.com/ArtemST2006/AvitoLab/internal/infra/positionstream"
)

func TestWatchTripPositionsMiddleware(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	spans := tracetest.NewSpanRecorder()
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	prevMeter, prevTracer, prevPropagator := otel.GetMeterProvider(), otel.GetTracerProvider(), otel.GetTextMapPropagator()
	propagator := propagation.TraceContext{}
	otel.SetMeterProvider(meter)
	otel.SetTracerProvider(tracer)
	otel.SetTextMapPropagator(propagator)
	t.Cleanup(func() {
		otel.SetMeterProvider(prevMeter)
		otel.SetTracerProvider(prevTracer)
		otel.SetTextMapPropagator(prevPropagator)
		ctx := context.WithoutCancel(t.Context())
		require.NoError(t, meter.Shutdown(ctx))
		require.NoError(t, tracer.Shutdown(ctx))
	})

	var logs bytes.Buffer
	options, err := grpcTrip.ServerInterceptors(slog.New(slog.NewJSONHandler(&logs, nil)))
	require.NoError(t, err)
	options = append(options, grpc.ChainStreamInterceptor(
		func(any, grpc.ServerStream, *grpc.StreamServerInfo, grpc.StreamHandler) error {
			panic("test stream panic")
		},
	))
	client, _ := startServer(t, positionstream.New(), nil, options...)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ctx, parent := tracer.Tracer("test").Start(ctx, "client")
	parentSpan := parent.SpanContext()
	carrier := propagation.MapCarrier{}
	propagator.Inject(ctx, carrier)
	parent.End()
	ctx = metadata.AppendToOutgoingContext(ctx, "traceparent", carrier.Get("traceparent"))

	watch, err := client.WatchTripPositions(ctx, &tripv1.WatchTripPositionsRequest{TripId: uuid.NewString()})
	require.NoError(t, err)
	_, err = watch.Recv()
	require.Equal(t, codes.Internal, status.Code(err))
	require.Contains(t, logs.String(), "gRPC panic")
	require.Contains(t, logs.String(), "gRPC request")

	ended := spans.Ended()
	require.Len(t, ended, 2)
	span := ended[1]
	require.Equal(t, tripv1.TripService_WatchTripPositions_FullMethodName, span.Name())
	require.Equal(t, parentSpan.TraceID(), span.SpanContext().TraceID())
	require.Equal(t, parentSpan.SpanID(), span.Parent().SpanID())

	var data metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(ctx, &data))
	require.Len(t, data.ScopeMetrics, 1)
	require.Len(t, data.ScopeMetrics[0].Metrics, 1)
	measurement := data.ScopeMetrics[0].Metrics[0]
	require.Equal(t, "rpc.server.duration", measurement.Name)
	histogram, ok := measurement.Data.(metricdata.Histogram[float64])
	require.True(t, ok)
	require.Len(t, histogram.DataPoints, 1)
	require.EqualValues(t, 1, histogram.DataPoints[0].Count)
	require.ElementsMatch(t, []attribute.KeyValue{
		attribute.String("rpc.method", "WatchTripPositions"),
		attribute.Int("rpc.grpc.status_code", int(codes.Internal)),
	}, histogram.DataPoints[0].Attributes.ToSlice())
}
