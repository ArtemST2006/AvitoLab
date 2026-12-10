// Package kafka implements the broker adapters used by Trip Service.
package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/ArtemST2006/AvitoLab/internal/model"
)

const tripCompletedEventType = "trip.completed"

type tripCompletedEvent struct {
	EventID    uuid.UUID `json:"event_id"`
	EventType  string    `json:"event_type"`
	TripID     uuid.UUID `json:"trip_id"`
	UserID     uuid.UUID `json:"user_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	Price      int64     `json:"price"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	OccurredAt time.Time `json:"occurred_at"`
}

//go:generate go tool mockgen -source=producer.go -destination=mocks_test.go -package=kafka
type producerClient interface {
	ProduceSync(context.Context, ...*kgo.Record) kgo.ProduceResults
	Close()
}

// Producer publishes trip events to the broker.
type Producer struct {
	client    producerClient
	topic     string
	timeout   time.Duration
	published metric.Int64Counter
	duration  metric.Float64Histogram
}

// NewProducer creates a client shared by all event publications.
func NewProducer(brokers []string, topic string, timeout time.Duration) (*Producer, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.AllowIdempotentProduceCancellation(),
	)
	if err != nil {
		return nil, fmt.Errorf("create broker producer: %w", err)
	}

	producer, err := newProducer(client, topic, timeout)
	if err != nil {
		client.Close()
		return nil, err
	}
	return producer, nil
}

func newProducer(client producerClient, topic string, timeout time.Duration) (*Producer, error) {
	meter := otel.Meter("tripgo/kafka")
	published, err := meter.Int64Counter("tripgo.events.published", metric.WithUnit("{event}"))
	if err != nil {
		return nil, fmt.Errorf("create published events counter: %w", err)
	}
	duration, err := meter.Float64Histogram("messaging.publish.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create publish duration histogram: %w", err)
	}
	return &Producer{client: client, topic: topic, timeout: timeout, published: published, duration: duration}, nil
}

// PublishTripCompleted sends one completion event and waits for the broker result.
func (p *Producer) PublishTripCompleted(ctx context.Context, trip model.Trip) (err error) {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	defer func() {
		result := "ok"
		if err != nil {
			result = "error"
		}
		p.published.Add(ctx, 1, metric.WithAttributes(
			attribute.String("event_type", tripCompletedEventType),
			attribute.String("result", result),
		))
	}()

	record, err := newTripCompletedRecord(p.topic, trip, time.Now())
	if err != nil {
		return err
	}

	ctx, span := otel.Tracer("tripgo/kafka").Start(ctx, "publish",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(attribute.String("messaging.destination.name", p.topic)),
	)
	defer span.End()

	headers := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, headers)
	for key, value := range headers {
		record.Headers = append(record.Headers, kgo.RecordHeader{
			Key:   key,
			Value: []byte(value),
		})
	}

	err = p.publish(ctx, record)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "publish failed")
		return fmt.Errorf("publish trip.completed to %s: %w", p.topic, err)
	}
	return nil
}

func (p *Producer) publish(ctx context.Context, record *kgo.Record) error {
	started := time.Now()
	err := p.client.ProduceSync(ctx, record).FirstErr()
	p.duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(
		attribute.String("messaging.destination.name", record.Topic),
	))
	return err
}

// Close releases the producer's connections.
func (p *Producer) Close() {
	p.client.Close()
}

func newTripCompletedRecord(topic string, trip model.Trip, now time.Time) (*kgo.Record, error) {
	if trip.FinishedAt == nil {
		return nil, fmt.Errorf("trip %s has no finish time", trip.ID)
	}

	event := tripCompletedEvent{
		EventID:    uuid.New(),
		EventType:  tripCompletedEventType,
		TripID:     trip.ID,
		UserID:     trip.UserID,
		DriverID:   trip.DriverID,
		Price:      trip.Price,
		StartedAt:  trip.StartedAt.UTC(),
		FinishedAt: trip.FinishedAt.UTC(),
		OccurredAt: now.UTC(),
	}

	body, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("encode trip.completed: %w", err)
	}

	return &kgo.Record{
		Topic: topic,
		Key:   []byte(event.TripID.String()),
		Value: body,
		Headers: []kgo.RecordHeader{
			{Key: "event_type", Value: []byte(event.EventType)},
			{Key: "event_id", Value: []byte(event.EventID.String())},
			{Key: "content-type", Value: []byte("application/json")},
		},
	}, nil
}
