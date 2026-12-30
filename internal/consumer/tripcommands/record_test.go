package tripcommands

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/ArtemST2006/AvitoLab/internal/model"
)

func TestMalformedCommandRequiresDLQAcknowledgement(t *testing.T) {
	for _, test := range []struct {
		name       string
		publishErr error
	}{
		{name: "acknowledged"},
		{name: "publish failed", publishErr: errors.New("broker unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			ctrl := gomock.NewController(t)
			handler := New(NewMockusecase(ctrl), time.Second)
			publisher := NewMockdeadLetterPublisher(ctrl)
			const dlqTopic = "trip.commands.v1.dlq"
			handle, err := handler.WithDLQ(publisher, dlqTopic, slog.New(slog.DiscardHandler))
			require.NoError(t, err)

			record := &kgo.Record{Topic: "trip.commands.v1", Key: []byte("driver"), Value: []byte("{")}
			publisher.EXPECT().PublishDeadLetter(gomock.Any(), dlqTopic, record, gomock.Any()).Return(test.publishErr)
			require.ErrorIs(t, handle(ctx, record), test.publishErr)
		})
	}
}

func TestConsumeContinuesPublishTrace(t *testing.T) {
	previousTracer, previousPropagator := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	spans := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	propagator := propagation.TraceContext{}
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagator)
	t.Cleanup(func() {
		otel.SetTracerProvider(previousTracer)
		otel.SetTextMapPropagator(previousPropagator)
		require.NoError(t, provider.Shutdown(context.WithoutCancel(t.Context())))
	})

	const topic = "trip.commands.v1"
	command := createTripCommand{
		CommandID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(),
		StartPoint: &coordinates{Latitude: new(0.0), Longitude: new(1.0)},
		EndPoint:   &coordinates{Latitude: new(2.0), Longitude: new(3.0)},
		Price:      new(int64(0)), IssuedAt: time.Now().UTC(),
	}
	payload, err := json.Marshal(command)
	require.NoError(t, err)
	data := model.TripData{
		UserID: command.UserID, DriverID: command.DriverID,
		StartPoint: model.Coordinates{Longitude: 1},
		EndPoint:   model.Coordinates{Latitude: 2, Longitude: 3},
	}

	ctrl := gomock.NewController(t)
	usecase := NewMockusecase(ctrl)
	handler := New(usecase, time.Second)
	publisher := NewMockdeadLetterPublisher(ctrl)
	handle, err := handler.WithDLQ(publisher, topic+".dlq", slog.New(slog.DiscardHandler))
	require.NoError(t, err)

	pubCtx, publish := provider.Tracer("test").Start(t.Context(), "publish", trace.WithSpanKind(trace.SpanKindProducer))
	publishContext := publish.SpanContext()
	carrier := propagation.MapCarrier{}
	propagator.Inject(pubCtx, carrier)
	publish.End()
	record := &kgo.Record{Topic: topic, Value: payload, Headers: []kgo.RecordHeader{
		{Key: "traceparent", Value: []byte(carrier.Get("traceparent"))},
	}}

	var handlerContext trace.SpanContext
	usecase.EXPECT().ExecuteCommand(gomock.Any(), command.CommandID, data).
		DoAndReturn(func(ctx context.Context, _ uuid.UUID, _ model.TripData) (bool, error) {
			handlerContext = trace.SpanContextFromContext(ctx)
			return false, nil
		})
	require.NoError(t, handle(t.Context(), record))

	ended := spans.Ended()
	require.Len(t, ended, 2)
	consume := ended[1]
	require.Equal(t, "consume", consume.Name())
	require.Equal(t, trace.SpanKindConsumer, consume.SpanKind())
	require.Equal(t, publishContext.TraceID(), consume.SpanContext().TraceID())
	require.Equal(t, publishContext.SpanID(), consume.Parent().SpanID())
	require.Equal(t, consume.SpanContext(), handlerContext)
	require.Contains(t, consume.Attributes(), attribute.String("messaging.destination.name", topic))
}
