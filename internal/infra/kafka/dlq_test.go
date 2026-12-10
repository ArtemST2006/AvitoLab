package kafka

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/mock/gomock"
)

func TestPublishDeadLetter(t *testing.T) {
	client := NewMockproducerClient(gomock.NewController(t))
	producer, err := newProducer(client, tripEventsTopic, time.Second)
	require.NoError(t, err)

	original := &kgo.Record{
		Topic: "trip.commands.v1", Partition: 2, Offset: 14,
		Key: []byte("driver"), Value: []byte("{"),
		Headers: []kgo.RecordHeader{{Key: "content-type", Value: []byte("application/json")}},
	}
	cause := errors.New("bad JSON")
	brokerErr := errors.New("broker unavailable")
	dlqTopic := original.Topic + ".dlq"

	client.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, records ...*kgo.Record) kgo.ProduceResults {
			require.Len(t, records, 1)
			record := records[0]
			require.Equal(t, dlqTopic, record.Topic)
			require.Equal(t, original.Key, record.Key)
			require.Equal(t, original.Value, record.Value)
			require.Len(t, record.Headers, 7)

			headers := make(map[string]string, len(record.Headers))
			for _, header := range record.Headers {
				headers[header.Key] = string(header.Value)
			}
			require.Equal(t, "application/json", headers["content-type"])
			require.Equal(t, "processing_failed", headers["dlq.reason"])
			require.Equal(t, cause.Error(), headers["dlq.error"])
			require.Equal(t, original.Topic, headers["dlq.original_topic"])
			require.Equal(t, "2", headers["dlq.original_partition"])
			require.Equal(t, "14", headers["dlq.original_offset"])
			_, parseErr := time.Parse(time.RFC3339, headers["dlq.occurred_at"])
			require.NoError(t, parseErr)
			return kgo.ProduceResults{{Record: record, Err: brokerErr}}
		},
	)

	require.ErrorIs(t, producer.PublishDeadLetter(t.Context(), dlqTopic, original, cause), brokerErr)
	require.Len(t, original.Headers, 1)
}
