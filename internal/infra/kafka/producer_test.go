package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/ArtemST2006/AvitoLab/internal/model"
)

const tripEventsTopic = "trip.events.v1"

func TestNewTripCompletedRecord(t *testing.T) {
	location := time.FixedZone("UTC+3", 3*60*60)
	startedAt := time.Date(2026, time.August, 24, 15, 0, 0, 0, location)
	finishedAt := startedAt.Add(18 * time.Minute)
	occurredAt := finishedAt.Add(time.Second)
	trip := model.Trip{
		ID:         uuid.New(),
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		Price:      1450,
		StartedAt:  startedAt,
		FinishedAt: &finishedAt,
	}
	record, err := newTripCompletedRecord(tripEventsTopic, trip, occurredAt)
	require.NoError(t, err)
	require.Equal(t, tripEventsTopic, record.Topic)
	require.Equal(t, trip.ID.String(), string(record.Key))

	var payload struct {
		EventID uuid.UUID `json:"event_id"`
	}
	require.NoError(t, json.Unmarshal(record.Value, &payload))
	require.NotEqual(t, uuid.Nil, payload.EventID)
	require.ElementsMatch(t, []kgo.RecordHeader{
		{Key: "event_type", Value: []byte("trip.completed")},
		{Key: "event_id", Value: []byte(payload.EventID.String())},
		{Key: "content-type", Value: []byte("application/json")},
	}, record.Headers)
	require.JSONEq(t, fmt.Sprintf(`{
		"event_id": %q,
		"event_type": "trip.completed",
		"trip_id": %q,
		"user_id": %q,
		"driver_id": %q,
		"price": 1450,
		"started_at": "2026-08-24T12:00:00Z",
		"finished_at": "2026-08-24T12:18:00Z",
		"occurred_at": "2026-08-24T12:18:01Z"
	}`, payload.EventID.String(), trip.ID.String(), trip.UserID.String(), trip.DriverID.String()), string(record.Value))
}

func TestPublishTripCompletedTracesAndMeasuresBrokerResult(t *testing.T) {
	for _, test := range []struct {
		result string
		err    error
	}{
		{result: "ok"},
		{result: "error", err: errors.New("broker unavailable")},
	} {
		t.Run(test.result, func(t *testing.T) {
			previousMeter, previousTracer := otel.GetMeterProvider(), otel.GetTracerProvider()
			previousPropagator := otel.GetTextMapPropagator()
			reader := sdkmetric.NewManualReader()
			meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			recorder := tracetest.NewSpanRecorder()
			tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
			otel.SetMeterProvider(meter)
			otel.SetTracerProvider(tracer)
			otel.SetTextMapPropagator(propagation.TraceContext{})
			t.Cleanup(func() {
				otel.SetMeterProvider(previousMeter)
				otel.SetTracerProvider(previousTracer)
				otel.SetTextMapPropagator(previousPropagator)
				require.NoError(t, meter.Shutdown(context.Background()))
				require.NoError(t, tracer.Shutdown(context.Background()))
			})

			client := NewMockproducerClient(gomock.NewController(t))
			producer, err := newProducer(client, tripEventsTopic, time.Second)
			require.NoError(t, err)
			var propagated trace.SpanContext
			client.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, records ...*kgo.Record) kgo.ProduceResults {
					require.Len(t, records, 1)
					headers := propagation.MapCarrier{}
					for _, header := range records[0].Headers {
						headers.Set(header.Key, string(header.Value))
					}
					ctx := propagation.TraceContext{}.Extract(t.Context(), headers)
					propagated = trace.SpanContextFromContext(ctx)
					return kgo.ProduceResults{{Record: records[0], Err: test.err}}
				},
			)

			ctx, parent := tracer.Tracer("test").Start(t.Context(), "finish")
			defer parent.End()
			finishedAt := time.Now()
			err = producer.PublishTripCompleted(ctx, model.Trip{ID: uuid.New(), FinishedAt: &finishedAt})
			require.ErrorIs(t, err, test.err)
			spans := recorder.Ended()
			require.Len(t, spans, 1)
			publish := spans[0]
			require.Equal(t, "publish", publish.Name())
			require.Equal(t, trace.SpanKindProducer, publish.SpanKind())
			require.Equal(t, parent.SpanContext().SpanID(), publish.Parent().SpanID())
			require.Equal(t, parent.SpanContext().TraceID(), propagated.TraceID())
			require.Equal(t, publish.SpanContext().SpanID(), propagated.SpanID())

			assertPublishMeasurements(t, reader, test.result)
		})
	}
}

func assertPublishMeasurements(t *testing.T, reader *sdkmetric.ManualReader, result string) {
	t.Helper()
	var data metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &data))
	require.Len(t, data.ScopeMetrics, 1)
	measurements := make(map[string]metricdata.Aggregation)
	for _, measurement := range data.ScopeMetrics[0].Metrics {
		measurements[measurement.Name] = measurement.Data
	}
	counter, ok := measurements["tripgo.events.published"].(metricdata.Sum[int64])
	require.True(t, ok)
	require.Len(t, counter.DataPoints, 1)
	require.EqualValues(t, 1, counter.DataPoints[0].Value)
	require.ElementsMatch(t, []attribute.KeyValue{
		attribute.String("event_type", "trip.completed"),
		attribute.String("result", result),
	}, counter.DataPoints[0].Attributes.ToSlice())

	duration, ok := measurements["messaging.publish.duration"].(metricdata.Histogram[float64])
	require.True(t, ok)
	require.Len(t, duration.DataPoints, 1)
	require.EqualValues(t, 1, duration.DataPoints[0].Count)
	require.Equal(t, []attribute.KeyValue{
		attribute.String("messaging.destination.name", tripEventsTopic),
	}, duration.DataPoints[0].Attributes.ToSlice())
}
