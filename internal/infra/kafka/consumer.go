package kafka

import (
	"context"
	"errors"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type partitionResult struct {
	last *kgo.Record
	err  error
}

// ConsumeBatch processes a bounded batch from one topic and commits handled offsets.
func ConsumeBatch(
	pollCtx, workCtx context.Context,
	client *kgo.Client,
	fetches kgo.Fetches,
	handle func(context.Context, *kgo.Record) error,
	commitTimeout time.Duration,
) error {
	defer client.AllowRebalance()

	partitions := make(map[int32][]*kgo.Record)
	fetches.EachRecord(func(record *kgo.Record) {
		partitions[record.Partition] = append(partitions[record.Partition], record)
	})

	results := make(chan partitionResult, len(partitions))
	for _, records := range partitions {
		go func() {
			var result partitionResult
			for _, record := range records {
				if pollCtx.Err() != nil || workCtx.Err() != nil {
					break
				}
				if err := handle(workCtx, record); err != nil {
					result.err = err
					break
				}
				result.last = record
			}
			results <- result
		}()
	}

	offsets := make([]*kgo.Record, 0, len(partitions))
	var batchErr error
	for range len(partitions) {
		result := <-results
		if result.last != nil {
			offsets = append(offsets, result.last)
		}
		batchErr = errors.Join(batchErr, result.err)
	}

	if len(offsets) == 0 {
		return batchErr
	}
	ctx, cancel := context.WithTimeout(workCtx, commitTimeout)
	defer cancel()
	return errors.Join(batchErr, client.CommitRecords(ctx, offsets...))
}
