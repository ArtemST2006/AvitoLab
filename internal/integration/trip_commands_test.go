//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/ArtemST2006/AvitoLab/internal/config"
	"github.com/ArtemST2006/AvitoLab/internal/consumer/tripcommands"
	"github.com/ArtemST2006/AvitoLab/internal/infra/kafka"
	"github.com/ArtemST2006/AvitoLab/internal/infra/postgres/transaction"
	"github.com/ArtemST2006/AvitoLab/internal/model"
	triprepo "github.com/ArtemST2006/AvitoLab/internal/repository/trip"
	"github.com/ArtemST2006/AvitoLab/internal/usecase/trip/create"
)

func TestTripCommandsThroughKafka(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	require.NotEmpty(t, dsn, "set DATABASE_URL and run make migrate")
	brokers := os.Getenv("BROKER_BROKERS")
	require.NotEmpty(t, brokers, "set BROKER_BROKERS from tripgoctl connect")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	name := "trip-commands-test-" + uuid.NewString()
	cfg := config.Broker{
		Brokers: strings.Split(brokers, ","), CommandsTopic: name, CommandsDLQTopic: name + ".dlq",
		ConsumerGroup: name, PublishTimeout: 2 * time.Second, CommitTimeout: 2 * time.Second,
	}
	for i := range cfg.Brokers {
		cfg.Brokers[i] = strings.TrimSpace(cfg.Brokers[i])
	}
	client, err := kgo.NewClient(kgo.SeedBrokers(cfg.Brokers...), kgo.AllowIdempotentProduceCancellation())
	require.NoError(t, err)
	t.Cleanup(client.Close)
	setupCommandTopics(t, ctx, client, cfg)

	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, pool.Ping(ctx))
	firstID, secondID := uuid.New(), uuid.New()
	firstDriver, secondDriver := uuid.New(), uuid.New()
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer stop()
		_, cleanupErr := pool.Exec(cleanupCtx, "DELETE FROM trips WHERE driver_id IN ($1, $2)", firstDriver, secondDriver)
		assert.NoError(t, cleanupErr)
	})

	repo := triprepo.New(pool)
	log := slog.New(slog.NewTextHandler(t.Output(), nil))
	producer, err := kafka.NewProducer(cfg.Brokers, cfg.CommandsTopic, cfg.PublishTimeout)
	require.NoError(t, err)
	t.Cleanup(producer.Close)
	handler := tripcommands.New(create.New(repo, repo, transaction.New(pool)), 3*time.Second)
	handle, err := handler.WithDLQ(producer, cfg.CommandsDLQTopic, log)
	require.NoError(t, err)

	pollCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		kafka.RunConsumer(pollCtx, ctx, cfg, handle, log)
	}()
	defer func() {
		stop()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("Kafka consumer did not stop")
		}
	}()

	first := commandRecord(t, cfg.CommandsTopic, firstID, firstDriver)
	duplicate := &kgo.Record{Topic: first.Topic, Key: first.Key, Value: first.Value, Headers: first.Headers}
	malformed := &kgo.Record{Topic: cfg.CommandsTopic, Key: []byte(firstDriver.String()), Value: []byte("{")}
	second := commandRecord(t, cfg.CommandsTopic, secondID, secondDriver)
	require.NoError(t, client.ProduceSync(ctx, first, duplicate, malformed, second).FirstErr())
	require.Greater(t, second.Offset, malformed.Offset)
	waitForCommandCommit(t, ctx, client, cfg, second.Offset+1)

	for _, row := range []struct{ commandID, driverID uuid.UUID }{{firstID, firstDriver}, {secondID, secondDriver}} {
		var count int
		require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM trips WHERE driver_id = $1", row.driverID).Scan(&count))
		require.Equal(t, 1, count)
		var recordedDriver uuid.UUID
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT trips.driver_id
			FROM processed_commands JOIN trips ON trips.id = processed_commands.trip_id
			WHERE command_id = $1`, row.commandID).Scan(&recordedDriver))
		require.Equal(t, row.driverID, recordedDriver)
	}
	checkDeadLetter(t, ctx, cfg, malformed)
}

func commandRecord(t *testing.T, topic string, commandID, driverID uuid.UUID) *kgo.Record {
	t.Helper()
	payload, err := json.Marshal(struct {
		model.TripData
		CommandID uuid.UUID `json:"command_id"`
		IssuedAt  time.Time `json:"issued_at"`
	}{
		TripData: model.TripData{
			UserID: uuid.New(), DriverID: driverID, Price: 100,
			StartPoint: model.Coordinates{Latitude: 55.75, Longitude: 37.62},
			EndPoint:   model.Coordinates{Latitude: 59.93, Longitude: 30.31},
		},
		CommandID: commandID, IssuedAt: time.Now().UTC(),
	})
	require.NoError(t, err)
	return &kgo.Record{
		Topic: topic, Key: []byte(driverID.String()), Value: payload,
		Headers: []kgo.RecordHeader{{Key: "content-type", Value: []byte("application/json")}},
	}
}

func setupCommandTopics(t *testing.T, ctx context.Context, client *kgo.Client, cfg config.Broker) {
	t.Helper()
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		groups := kmsg.NewPtrDeleteGroupsRequest()
		groups.Groups = []string{cfg.ConsumerGroup}
		groupsResp, err := groups.RequestWith(cleanupCtx, client)
		if assert.NoError(t, err) {
			for _, group := range groupsResp.Groups {
				if group.ErrorCode != kerr.GroupIDNotFound.Code {
					assert.NoError(t, kerr.ErrorForCode(group.ErrorCode))
				}
			}
		}
		topics := kmsg.NewPtrDeleteTopicsRequest()
		topics.TopicNames = []string{cfg.CommandsTopic, cfg.CommandsDLQTopic}
		topics.Topics = []kmsg.DeleteTopicsRequestTopic{{Topic: &cfg.CommandsTopic}, {Topic: &cfg.CommandsDLQTopic}}
		topicsResp, err := topics.RequestWith(cleanupCtx, client)
		if assert.NoError(t, err) {
			for _, topic := range topicsResp.Topics {
				if topic.ErrorCode != kerr.UnknownTopicOrPartition.Code {
					assert.NoError(t, kerr.ErrorForCode(topic.ErrorCode))
				}
			}
		}
	})

	req := kmsg.NewPtrCreateTopicsRequest()
	req.Topics = []kmsg.CreateTopicsRequestTopic{
		{Topic: cfg.CommandsTopic, NumPartitions: 1, ReplicationFactor: 1},
		{Topic: cfg.CommandsDLQTopic, NumPartitions: 1, ReplicationFactor: 1},
	}
	resp, err := req.RequestWith(ctx, client)
	require.NoError(t, err)
	require.Len(t, resp.Topics, len(req.Topics))
	for _, topic := range resp.Topics {
		require.NoError(t, kerr.ErrorForCode(topic.ErrorCode), "create topic %s", topic.Topic)
	}
}

func waitForCommandCommit(t *testing.T, ctx context.Context, client *kgo.Client, cfg config.Broker, offset int64) {
	t.Helper()
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		req := kmsg.NewPtrOffsetFetchRequest()
		req.Group = cfg.ConsumerGroup
		req.Topics = []kmsg.OffsetFetchRequestTopic{{Topic: cfg.CommandsTopic, Partitions: []int32{0}}}
		queryCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		resp, err := req.RequestWith(queryCtx, client)
		if !assert.NoError(collect, err) || !assert.NoError(collect, kerr.ErrorForCode(resp.ErrorCode)) {
			return
		}
		if assert.Len(collect, resp.Topics, 1) && assert.Len(collect, resp.Topics[0].Partitions, 1) {
			partition := resp.Topics[0].Partitions[0]
			assert.NoError(collect, kerr.ErrorForCode(partition.ErrorCode))
			assert.Equal(collect, offset, partition.Offset)
		}
	}, 15*time.Second, 100*time.Millisecond)
}

func checkDeadLetter(t *testing.T, ctx context.Context, cfg config.Broker, original *kgo.Record) {
	t.Helper()
	reader, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{cfg.CommandsDLQTopic: {0: kgo.NewOffset().AtStart()}}),
	)
	require.NoError(t, err)
	defer reader.Close()
	fetches := reader.PollRecords(ctx, 1)
	require.NoError(t, fetches.Err())
	records := fetches.Records()
	require.Len(t, records, 1)
	require.Equal(t, original.Key, records[0].Key)
	require.Equal(t, original.Value, records[0].Value)

	headers := make(map[string]string, len(records[0].Headers))
	for _, header := range records[0].Headers {
		headers[header.Key] = string(header.Value)
	}
	require.Equal(t, original.Topic, headers["dlq.original_topic"])
	require.Equal(t, strconv.FormatInt(original.Offset, 10), headers["dlq.original_offset"])
}
