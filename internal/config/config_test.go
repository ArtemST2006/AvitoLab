package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	brokerBrokersEnv   = "BROKER_BROKERS"
	publishTimeoutEnv  = "BROKER_PUBLISH_TIMEOUT"
	commitTimeoutEnv   = "BROKER_COMMIT_TIMEOUT"
	eventsTopicEnv     = "TRIP_EVENTS_TOPIC"
	commandsTopicEnv   = "TRIP_COMMANDS_TOPIC"
	commandsDLQEnv     = "TRIP_COMMANDS_DLQ_TOPIC"
	consumerGroupEnv   = "CONSUMER_GROUP"
	shutdownTimeoutEnv = "SHUTDOWN_TIMEOUT"
	readTimeoutEnv     = "HTTP_READ_TIMEOUT"
	queryTimeoutEnv    = "DATABASE_QUERY_TIMEOUT"
	maxConnsEnv        = "DATABASE_MAX_CONNS"
	minConnsEnv        = "DATABASE_MIN_CONNS"
	defaultTimeout     = "10s"
)

func TestLoadRejectsInvalidSettings(t *testing.T) {
	for _, setting := range []struct {
		name  string
		value string
		want  string
	}{
		{shutdownTimeoutEnv, "0s", shutdownTimeoutEnv},
		{readTimeoutEnv, "0s", readTimeoutEnv},
		{queryTimeoutEnv, "-1s", queryTimeoutEnv},
		{maxConnsEnv, "0", maxConnsEnv},
		{minConnsEnv, "11", minConnsEnv},
		{brokerBrokersEnv, "", "BROKER_BROKERS must contain at least one address"},
		{brokerBrokersEnv, "localhost:19092,", "BROKER_BROKERS contains an empty address"},
		{publishTimeoutEnv, "0s", publishTimeoutEnv},
		{commitTimeoutEnv, "0s", commitTimeoutEnv},
		{eventsTopicEnv, "", eventsTopicEnv + " must not be empty"},
		{commandsTopicEnv, "   ", commandsTopicEnv + " must not be empty"},
		{commandsDLQEnv, "", commandsDLQEnv + " must not be empty"},
		{consumerGroupEnv, "", consumerGroupEnv + " must not be empty"},
	} {
		t.Run(setting.name, func(t *testing.T) {
			setValidEnvironment(t)
			t.Setenv(setting.name, setting.value)
			_, err := Load()
			require.ErrorContains(t, err, setting.want)
		})
	}
}

func TestLoadValidSettings(t *testing.T) {
	setValidEnvironment(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, ":8080", cfg.HTTPServer.Address)
	require.EqualValues(t, 10, cfg.Database.MaxConns)
}

func TestLoadBrokerSettings(t *testing.T) {
	setValidEnvironment(t)
	t.Setenv(brokerBrokersEnv, "localhost:19092, localhost:29092")
	t.Setenv(publishTimeoutEnv, "750ms")
	t.Setenv(commitTimeoutEnv, "500ms")
	t.Setenv(eventsTopicEnv, "test.events")
	t.Setenv(commandsTopicEnv, "test.commands")
	t.Setenv(commandsDLQEnv, "test.commands.dlq")
	t.Setenv(consumerGroupEnv, "test-trip-service")

	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, []string{"localhost:19092", "localhost:29092"}, cfg.Broker.Brokers)
	require.Equal(t, 750*time.Millisecond, cfg.Broker.PublishTimeout)
	require.Equal(t, 500*time.Millisecond, cfg.Broker.CommitTimeout)
	require.Equal(t, "test.events", cfg.Broker.EventsTopic)
	require.Equal(t, "test.commands", cfg.Broker.CommandsTopic)
	require.Equal(t, "test.commands.dlq", cfg.Broker.CommandsDLQTopic)
	require.Equal(t, "test-trip-service", cfg.Broker.ConsumerGroup)
}

func TestLoadRejectsCommandsTopicAsDLQ(t *testing.T) {
	setValidEnvironment(t)
	t.Setenv(eventsTopicEnv, "test.other.events")
	t.Setenv(commandsTopicEnv, "test.shared.commands")
	t.Setenv(commandsDLQEnv, "test.shared.commands")
	t.Setenv(consumerGroupEnv, "test-other-trip-service")

	_, err := Load()
	require.ErrorContains(t, err, "must be distinct")
}

func setValidEnvironment(t *testing.T) {
	t.Helper()
	for name, value := range map[string]string{
		"CONFIG_PATH":                "",
		"HTTP_ADDR":                  ":8080",
		"LOG_LEVEL":                  "info",
		shutdownTimeoutEnv:           defaultTimeout,
		"HTTP_READ_HEADER_TIMEOUT":   "5s",
		"HTTP_READ_TIMEOUT":          "10s",
		"HTTP_WRITE_TIMEOUT":         "10s",
		"HTTP_IDLE_TIMEOUT":          "60s",
		"DATABASE_URL":               "postgres://localhost:5432/example",
		"DATABASE_MAX_CONNS":         "10",
		"DATABASE_MIN_CONNS":         "2",
		"DATABASE_MAX_CONN_LIFETIME": "30m",
		"DATABASE_CONNECT_TIMEOUT":   "5s",
		"DATABASE_QUERY_TIMEOUT":     "3s",
		"PUSH_GRPC_ADDR":             "localhost:9095",
		"GRPC_ADDR":                  ":9091",
		brokerBrokersEnv:             "localhost:19092",
	} {
		t.Setenv(name, value)
	}
}
