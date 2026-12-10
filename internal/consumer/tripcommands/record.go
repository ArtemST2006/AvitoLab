package tripcommands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// WithDLQ returns a handler for ConsumeBatch.
func (h *Handler) WithDLQ(
	publisher deadLetterPublisher,
	topic string,
	log *slog.Logger,
) (func(context.Context, *kgo.Record) error, error) {
	consumed, err := otel.Meter("tripgo/kafka").Int64Counter("tripgo.commands.consumed",
		metric.WithUnit("{command}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create commands consumed counter: %w", err)
	}
	tracer := otel.Tracer("tripgo/kafka")

	return func(ctx context.Context, record *kgo.Record) error {
		headers := propagation.MapCarrier{}
		for _, header := range record.Headers {
			headers.Set(header.Key, string(header.Value))
		}
		ctx = otel.GetTextMapPropagator().Extract(ctx, headers)
		ctx, span := tracer.Start(ctx, "consume", trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(attribute.String("messaging.destination.name", record.Topic)),
		)
		defer span.End()

		duplicate, handleErr := h.Handle(ctx, record.Value)
		var result string
		switch {
		case handleErr != nil:
			span.RecordError(handleErr)
			span.SetStatus(codes.Error, "command processing failed")
			if publishErr := publisher.PublishDeadLetter(ctx, topic, record, handleErr); publishErr != nil {
				span.RecordError(publishErr)
				return errors.Join(handleErr, publishErr)
			}
			log.ErrorContext(ctx, "trip command sent to DLQ",
				slog.String("topic", record.Topic),
				slog.Int("partition", int(record.Partition)),
				slog.Int64("offset", record.Offset),
				slog.Any("error", handleErr),
			)
			result = "dlq"
		case duplicate:
			result = "duplicate"
		default:
			result = "ok"
			log.InfoContext(ctx, "trip created from command",
				slog.String("topic", record.Topic),
				slog.Int("partition", int(record.Partition)),
				slog.Int64("offset", record.Offset),
			)
		}

		span.SetAttributes(attribute.String("result", result))
		consumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
		return nil
	}, nil
}
