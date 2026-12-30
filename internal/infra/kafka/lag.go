package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

//go:generate go tool mockgen -source=lag.go -destination=lag_mocks_test.go -package=kafka
type lagClient interface {
	Request(context.Context, kmsg.Request) (kmsg.Response, error)
}

func registerConsumerLag(client lagClient, topic, group string, timeout time.Duration, log *slog.Logger) (metric.Registration, error) {
	meter := otel.Meter("tripgo/kafka")
	gauge, err := meter.Int64ObservableGauge("tripgo.consumer.lag", metric.WithUnit("{message}"))
	if err != nil {
		return nil, err
	}

	return meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		queryCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		lag, err := consumerLag(queryCtx, client, topic, group)
		if err != nil {
			log.WarnContext(ctx, "measure consumer lag failed", slog.Any("error", err))
			return nil
		}
		observer.ObserveInt64(gauge, lag)
		return nil
	}, gauge)
}

func consumerLag(ctx context.Context, client lagClient, topic, group string) (int64, error) {
	metadata := kmsg.NewPtrMetadataRequest()
	metadata.Topics = []kmsg.MetadataRequestTopic{{Topic: &topic}}
	response, err := metadata.RequestWith(ctx, client)
	if err != nil {
		return 0, fmt.Errorf("fetch command topic metadata: %w", err)
	}
	if len(response.Topics) != 1 || response.Topics[0].Topic == nil || *response.Topics[0].Topic != topic {
		return 0, fmt.Errorf("missing metadata for topic %q", topic)
	}
	topicMetadata := response.Topics[0]
	if topicErr := kerr.ErrorForCode(topicMetadata.ErrorCode); topicErr != nil {
		return 0, fmt.Errorf("describe topic %q: %w", topic, topicErr)
	}
	partitions := make([]int32, 0, len(topicMetadata.Partitions))
	for _, partition := range topicMetadata.Partitions {
		partitions = append(partitions, partition.Partition)
	}

	committed, err := committedOffsets(ctx, client, group, topic, partitions)
	if err != nil {
		return 0, err
	}
	const earliest, latest = -2, -1
	start, err := topicOffsets(ctx, client, topic, partitions, earliest)
	if err != nil {
		return 0, err
	}
	end, err := topicOffsets(ctx, client, topic, partitions, latest)
	if err != nil {
		return 0, err
	}

	var lag int64
	for _, partition := range partitions {
		// A new group starts at the log start. Retention can also advance it past a commit.
		next := max(start[partition], committed[partition])
		lag += max(0, end[partition]-next)
	}
	return lag, nil
}

func committedOffsets(ctx context.Context, client lagClient, group, topic string, partitions []int32) (map[int32]int64, error) {
	req := kmsg.NewPtrOffsetFetchRequest()
	req.Group = group
	req.Topics = []kmsg.OffsetFetchRequestTopic{{Topic: topic, Partitions: partitions}}
	resp, err := req.RequestWith(ctx, client)
	if err == nil {
		err = kerr.ErrorForCode(resp.ErrorCode)
	}
	if errors.Is(err, kerr.GroupIDNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fetch committed offsets for group %q: %w", group, err)
	}

	offsets := make(map[int32]int64, len(partitions))
	for _, entry := range resp.Topics {
		for _, partition := range entry.Partitions {
			if err := kerr.ErrorForCode(partition.ErrorCode); err != nil {
				return nil, fmt.Errorf("fetch committed offset for partition %d: %w", partition.Partition, err)
			}
			offsets[partition.Partition] = partition.Offset
		}
	}
	return offsets, nil
}

func topicOffsets(ctx context.Context, client lagClient, topic string, partitions []int32, timestamp int64) (map[int32]int64, error) {
	req := kmsg.NewPtrListOffsetsRequest()
	query := kmsg.ListOffsetsRequestTopic{
		Topic:      topic,
		Partitions: make([]kmsg.ListOffsetsRequestTopicPartition, 0, len(partitions)),
	}
	for _, partition := range partitions {
		query.Partitions = append(query.Partitions, kmsg.ListOffsetsRequestTopicPartition{
			Partition: partition, Timestamp: timestamp, CurrentLeaderEpoch: -1,
		})
	}
	req.Topics = []kmsg.ListOffsetsRequestTopic{query}
	resp, err := req.RequestWith(ctx, client)
	if err != nil {
		return nil, fmt.Errorf("list offsets for topic %q: %w", topic, err)
	}

	offsets := make(map[int32]int64, len(partitions))
	for _, entry := range resp.Topics {
		for _, partition := range entry.Partitions {
			if err := kerr.ErrorForCode(partition.ErrorCode); err != nil {
				return nil, fmt.Errorf("list offset for partition %d: %w", partition.Partition, err)
			}
			offsets[partition.Partition] = partition.Offset
		}
	}
	for _, partition := range partitions {
		if _, ok := offsets[partition]; !ok {
			return nil, fmt.Errorf("missing offset for topic %q partition %d", topic, partition)
		}
	}
	return offsets, nil
}
