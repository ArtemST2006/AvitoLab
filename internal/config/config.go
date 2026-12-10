// Package config загружает настройки сервиса из .env и переменных окружения.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ilyakaznacheev/cleanenv"
)

// Config — настройки Trip Service.
type Config struct {
	Env      string `yaml:"env" env:"ENV" env-default:"local"`
	LogLevel string `yaml:"log_level" env:"LOG_LEVEL" env-required:"true"`

	ShutdownTimeout time.Duration `yaml:"shutdown_timeout" env:"SHUTDOWN_TIMEOUT" env-required:"true"`

	HTTPServer  HTTPServer `yaml:"http-server"`
	GRPCAddress string     `env:"GRPC_ADDR" env-required:"true"`
	Database    Database   `yaml:"database"`
	Broker      Broker     `yaml:"broker"`

	PositionStaleAfter    time.Duration `env:"POSITION_STALE_AFTER" env-default:"60s"`
	PositionCheckInterval time.Duration `env:"POSITION_CHECK_INTERVAL" env-default:"30s"`

	PositionWorkers    int           `env:"POSITION_WORKERS" env-default:"4"`
	PositionQueueSize  int           `env:"POSITION_QUEUE_SIZE" env-default:"100"`
	PushGRPCAddress    string        `env:"PUSH_GRPC_ADDR" env-required:"true"`
	PushRequestTimeout time.Duration `env:"PUSH_REQUEST_TIMEOUT" env-default:"1s"`
}

// HTTPServer — настройки HTTP-сервера.
type HTTPServer struct {
	Address string `yaml:"address" env:"HTTP_ADDR" env-required:"true"`

	ReadHeaderTimeout time.Duration `yaml:"read_header_timeout" env:"HTTP_READ_HEADER_TIMEOUT" env-default:"5s"`
	ReadTimeout       time.Duration `yaml:"read_timeout" env:"HTTP_READ_TIMEOUT" env-default:"10s"`
	WriteTimeout      time.Duration `yaml:"write_timeout" env:"HTTP_WRITE_TIMEOUT" env-default:"10s"`
	IdleTimeout       time.Duration `yaml:"idle_timeout" env:"HTTP_IDLE_TIMEOUT" env-default:"60s"`
}

// Broker — настройки подключения к Redpanda и топиков.
type Broker struct {
	Brokers          []string      `env:"BROKER_BROKERS" env-required:"true" env-separator:","`
	EventsTopic      string        `env:"TRIP_EVENTS_TOPIC" env-default:"trip.events.v1"`
	CommandsTopic    string        `env:"TRIP_COMMANDS_TOPIC" env-default:"trip.commands.v1"`
	CommandsDLQTopic string        `env:"TRIP_COMMANDS_DLQ_TOPIC" env-default:"trip.commands.v1.dlq"`
	ConsumerGroup    string        `env:"CONSUMER_GROUP" env-default:"trip-service"`
	PublishTimeout   time.Duration `env:"BROKER_PUBLISH_TIMEOUT" env-default:"1s"`
	CommitTimeout    time.Duration `env:"BROKER_COMMIT_TIMEOUT" env-default:"1s"`
}

// Database — настройки подключения к PostgreSQL.
type Database struct {
	URL             string        `yaml:"url" env:"DATABASE_URL" env-required:"true"`
	MaxConns        int32         `yaml:"max_conns" env:"DATABASE_MAX_CONNS" env-required:"true"`
	MinConns        int32         `yaml:"min_conns" env:"DATABASE_MIN_CONNS" env-required:"true"`
	MaxConnLifetime time.Duration `yaml:"max_conn_lifetime" env:"DATABASE_MAX_CONN_LIFETIME" env-required:"true"`
	ConnectTimeout  time.Duration `yaml:"connect_timeout" env:"DATABASE_CONNECT_TIMEOUT" env-required:"true"`
	QueryTimeout    time.Duration `yaml:"query_timeout" env:"DATABASE_QUERY_TIMEOUT" env-required:"true"`
}

// Load читает YAML-файл CONFIG_PATH, если он задан, и затем переменные окружения.
// Переменные окружения перекрывают значения из файла.
func Load() (*Config, error) {
	var cfg Config

	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		if err := cleanenv.ReadEnv(&cfg); err != nil {
			return nil, fmt.Errorf("load config from environment: %w", err)
		}
		return validate(&cfg)
	}

	// #nosec G703 -- CONFIG_PATH is an operator-provided path to the service configuration.
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		if readErr := cleanenv.ReadEnv(&cfg); readErr != nil {
			return nil, fmt.Errorf("load config from environment: %w", readErr)
		}
		return validate(&cfg)
	} else if err != nil {
		return nil, fmt.Errorf("inspect config %q: %w", configPath, err)
	}
	if err := cleanenv.ReadConfig(configPath, &cfg); err != nil {
		return nil, fmt.Errorf("load config from %q and environment: %w", configPath, err)
	}

	return validate(&cfg)
}

func validate(cfg *Config) (*Config, error) {
	for _, value := range []struct {
		name     string
		duration time.Duration
	}{
		{"SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout},
		{"HTTP_READ_HEADER_TIMEOUT", cfg.HTTPServer.ReadHeaderTimeout},
		{"HTTP_READ_TIMEOUT", cfg.HTTPServer.ReadTimeout},
		{"HTTP_WRITE_TIMEOUT", cfg.HTTPServer.WriteTimeout},
		{"HTTP_IDLE_TIMEOUT", cfg.HTTPServer.IdleTimeout},
		{"DATABASE_MAX_CONN_LIFETIME", cfg.Database.MaxConnLifetime},
		{"DATABASE_CONNECT_TIMEOUT", cfg.Database.ConnectTimeout},
		{"DATABASE_QUERY_TIMEOUT", cfg.Database.QueryTimeout},
		{"POSITION_STALE_AFTER", cfg.PositionStaleAfter},
		{"POSITION_CHECK_INTERVAL", cfg.PositionCheckInterval},
		{"PUSH_REQUEST_TIMEOUT", cfg.PushRequestTimeout},
		{"BROKER_PUBLISH_TIMEOUT", cfg.Broker.PublishTimeout},
		{"BROKER_COMMIT_TIMEOUT", cfg.Broker.CommitTimeout},
	} {
		if value.duration <= 0 {
			return nil, fmt.Errorf("%s must be positive", value.name)
		}
	}
	if cfg.PositionWorkers <= 0 {
		return nil, fmt.Errorf("POSITION_WORKERS must be positive")
	}
	if cfg.PositionQueueSize <= 0 {
		return nil, fmt.Errorf("POSITION_QUEUE_SIZE must be positive")
	}
	if cfg.Database.MaxConns <= 0 {
		return nil, fmt.Errorf("DATABASE_MAX_CONNS must be positive")
	}
	if cfg.Database.MinConns < 0 || cfg.Database.MinConns > cfg.Database.MaxConns {
		return nil, fmt.Errorf("DATABASE_MIN_CONNS must be between 0 and DATABASE_MAX_CONNS")
	}
	if len(cfg.Broker.Brokers) == 0 {
		return nil, fmt.Errorf("BROKER_BROKERS must contain at least one address")
	}
	for i, address := range cfg.Broker.Brokers {
		address = strings.TrimSpace(address)
		if address == "" {
			return nil, fmt.Errorf("BROKER_BROKERS contains an empty address")
		}
		cfg.Broker.Brokers[i] = address
	}
	for _, setting := range []struct {
		name  string
		value string
	}{
		{"TRIP_EVENTS_TOPIC", cfg.Broker.EventsTopic},
		{"TRIP_COMMANDS_TOPIC", cfg.Broker.CommandsTopic},
		{"TRIP_COMMANDS_DLQ_TOPIC", cfg.Broker.CommandsDLQTopic},
		{"CONSUMER_GROUP", cfg.Broker.ConsumerGroup},
	} {
		if strings.TrimSpace(setting.value) == "" {
			return nil, fmt.Errorf("%s must not be empty", setting.name)
		}
	}

	if cfg.Broker.EventsTopic == cfg.Broker.CommandsTopic ||
		cfg.Broker.EventsTopic == cfg.Broker.CommandsDLQTopic ||
		cfg.Broker.CommandsTopic == cfg.Broker.CommandsDLQTopic {
		return nil, fmt.Errorf("TRIP_EVENTS_TOPIC, TRIP_COMMANDS_TOPIC and TRIP_COMMANDS_DLQ_TOPIC must be distinct")
	}
	return cfg, nil
}
