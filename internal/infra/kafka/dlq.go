package kafka

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// PublishDeadLetter sends the original message to the DLQ and waits for acknowledgement.
func (p *Producer) PublishDeadLetter(ctx context.Context, topic string, original *kgo.Record, cause error) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	record := &kgo.Record{
		Topic: topic,
		Key:   original.Key,
		Value: original.Value,
		Headers: append(slices.Clone(original.Headers),
			kgo.RecordHeader{Key: "dlq.reason", Value: []byte("processing_failed")},
			kgo.RecordHeader{Key: "dlq.error", Value: []byte(cause.Error())},
			kgo.RecordHeader{Key: "dlq.original_topic", Value: []byte(original.Topic)},
			kgo.RecordHeader{Key: "dlq.original_partition", Value: []byte(strconv.Itoa(int(original.Partition)))},
			kgo.RecordHeader{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(original.Offset, 10))},
			kgo.RecordHeader{Key: "dlq.occurred_at", Value: []byte(time.Now().UTC().Format(time.RFC3339))},
		),
	}

	if err := p.publish(ctx, record); err != nil {
		return fmt.Errorf("publish to DLQ %s: %w", topic, err)
	}
	return nil
}
