package kafka

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kmsg"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/mock/gomock"
)

func TestConsumerLagGaugeUsesCommittedOffsetsAndLogBounds(t *testing.T) {
	const topic = "trip.commands.v1"
	const group = "trip-service"
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	t.Cleanup(func() {
		otel.SetMeterProvider(previous)
		require.NoError(t, provider.Shutdown(context.WithoutCancel(t.Context())))
	})

	client := NewMocklagClient(gomock.NewController(t))
	gomock.InOrder(
		client.EXPECT().Request(gomock.Any(), gomock.Cond(func(req *kmsg.MetadataRequest) bool {
			return len(req.Topics) == 1 && req.Topics[0].Topic != nil && *req.Topics[0].Topic == topic
		})).Return(&kmsg.MetadataResponse{Topics: []kmsg.MetadataResponseTopic{{
			Topic: new(topic), Partitions: []kmsg.MetadataResponseTopicPartition{
				{Partition: 0}, {Partition: 1}, {Partition: 2}, {Partition: 3},
			},
		}}}, nil),
		client.EXPECT().Request(gomock.Any(), gomock.Cond(func(req *kmsg.OffsetFetchRequest) bool {
			return req.Group == group && len(req.Topics) == 1 && req.Topics[0].Topic == topic &&
				len(req.Topics[0].Partitions) == 4
		})).Return(&kmsg.OffsetFetchResponse{Topics: []kmsg.OffsetFetchResponseTopic{{
			Topic: topic, Partitions: []kmsg.OffsetFetchResponseTopicPartition{
				{Partition: 0, Offset: 9},
				{Partition: 1, Offset: -1},
				{Partition: 2, Offset: 2},
				{Partition: 3, Offset: 10},
			},
		}}}, nil),
		expectTopicOffsets(client, topic, -2, []int64{0, 3, 5, 0}),
		expectTopicOffsets(client, topic, -1, []int64{12, 4, 8, 8}),
	)

	registration, err := registerConsumerLag(client, topic, group, time.Second, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, registration.Unregister()) })

	var data metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &data))
	require.Len(t, data.ScopeMetrics, 1)
	require.Len(t, data.ScopeMetrics[0].Metrics, 1)
	measurement := data.ScopeMetrics[0].Metrics[0]
	require.Equal(t, "tripgo.consumer.lag", measurement.Name)
	gauge, ok := measurement.Data.(metricdata.Gauge[int64])
	require.True(t, ok)
	require.Len(t, gauge.DataPoints, 1)
	require.EqualValues(t, 7, gauge.DataPoints[0].Value)
	require.Empty(t, gauge.DataPoints[0].Attributes.ToSlice())
}

func expectTopicOffsets(client *MocklagClient, topic string, timestamp int64, offsets []int64) *gomock.Call {
	partitions := make([]kmsg.ListOffsetsResponseTopicPartition, 0, len(offsets))
	for partition, offset := range offsets {
		partitions = append(partitions, kmsg.ListOffsetsResponseTopicPartition{Partition: int32(partition), Offset: offset})
	}
	return client.EXPECT().Request(gomock.Any(), gomock.Cond(func(req *kmsg.ListOffsetsRequest) bool {
		if len(req.Topics) != 1 || req.Topics[0].Topic != topic || len(req.Topics[0].Partitions) != len(offsets) {
			return false
		}
		for _, partition := range req.Topics[0].Partitions {
			if partition.Timestamp != timestamp {
				return false
			}
		}
		return true
	})).Return(&kmsg.ListOffsetsResponse{Topics: []kmsg.ListOffsetsResponseTopic{{
		Topic: topic, Partitions: partitions,
	}}}, nil)
}
