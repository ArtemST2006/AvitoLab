package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/ArtemST2006/AvitoLab/internal/config"
)

// RunConsumer reads commands until polling is canceled.
func RunConsumer(
	pollCtx, workCtx context.Context,
	cfg config.Broker,
	handle func(context.Context, *kgo.Record) error,
	log *slog.Logger,
) {
	opts := []kgo.Opt{
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ConsumerGroup(cfg.ConsumerGroup),
		kgo.ConsumeTopics(cfg.CommandsTopic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
	}

	log.InfoContext(workCtx, "trip commands consumer started")
	defer log.InfoContext(workCtx, "trip commands consumer stopped")

	for pollCtx.Err() == nil {
		err := consumeSession(pollCtx, workCtx, opts, handle, cfg, log)
		if pollCtx.Err() != nil {
			return
		}
		log.ErrorContext(workCtx, "restart trip commands consumer", slog.Any("error", err))

		select {
		case <-pollCtx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func consumeSession(
	pollCtx, workCtx context.Context,
	opts []kgo.Opt,
	handle func(context.Context, *kgo.Record) error,
	cfg config.Broker,
	log *slog.Logger,
) error {
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return fmt.Errorf("create commands consumer: %w", err)
	}
	defer func() {
		client.AllowRebalance()
		leaveCtx, cancel := context.WithTimeout(context.WithoutCancel(pollCtx), cfg.CommitTimeout)
		defer cancel()
		_ = client.LeaveGroupContext(leaveCtx)
		client.Close()
	}()

	lag, err := registerConsumerLag(client, cfg.CommandsTopic, cfg.ConsumerGroup, cfg.CommitTimeout, log)
	if err != nil {
		return fmt.Errorf("register consumer lag: %w", err)
	}
	defer func() { _ = lag.Unregister() }()

	const batchSize = 8
	for pollCtx.Err() == nil {
		fetches := client.PollRecords(pollCtx, batchSize)
		if pollCtx.Err() != nil {
			return nil
		}
		batchErr := ConsumeBatch(pollCtx, workCtx, client, fetches, handle, cfg.CommitTimeout)
		if err := errors.Join(fetches.Err(), batchErr); err != nil {
			return err
		}
	}
	return nil
}
