package config

import (
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/go-playground/validator/v10"
)

type Config struct {
	LogLevel          slog.Level    `env:"LOG_LEVEL,required,notEmpty"`
	ShutdownTimeout   time.Duration `env:"SHUTDOWN_TIMEOUT,required,notEmpty" validate:"gt=0"`
	IdempotencyKeyTTL time.Duration `env:"IDEMPOTENCY_KEY_TTL" envDefault:"24h" validate:"gt=0"`
	HTTP              HTTP
	DB                DB
	Telemetry         Telemetry
	Positions         Positions
	Push              Push
	GRPC              GRPC
	Broker            Broker
	Outbox            Outbox
}

type GRPC struct {
	Addr string `env:"GRPC_ADDR,required,notEmpty"`
}

type Broker struct {
	Brokers          []string      `env:"BROKER_BROKERS,required,notEmpty" validate:"min=1,dive,hostname_port"`
	RequestTimeout   time.Duration `env:"BROKER_REQUEST_TIMEOUT" envDefault:"2s" validate:"gt=0"`
	PublishTimeout   time.Duration `env:"BROKER_PUBLISH_TIMEOUT" envDefault:"7s" validate:"gtefield=RequestTimeout"`
	Retry            Retry         `envPrefix:"BROKER_"`
	EventsTopic      string        `env:"TRIP_EVENTS_TOPIC" envDefault:"trip.events.v1" validate:"required"`
	CommandsTopic    string        `env:"TRIP_COMMANDS_TOPIC" envDefault:"trip.commands.v1" validate:"required"`
	CommandsDLQTopic string        `env:"TRIP_COMMANDS_DLQ_TOPIC" envDefault:"trip.commands.v1.dlq" validate:"required"`
	ConsumerGroup    string        `env:"CONSUMER_GROUP" envDefault:"trip-service" validate:"required"`
}

type Positions struct {
	CheckInterval time.Duration `env:"POSITION_CHECK_INTERVAL" envDefault:"30s" validate:"gt=0"`
	StaleAfter    time.Duration `env:"POSITION_STALE_AFTER"    envDefault:"60s" validate:"gt=0"`
	Workers       int           `env:"POSITION_WORKERS"        envDefault:"4"   validate:"gt=0"`
	QueueSize     int           `env:"POSITION_QUEUE_SIZE"     envDefault:"100" validate:"gt=0"`
}

type Push struct {
	GRPCAddr       string        `env:"PUSH_GRPC_ADDR,required,notEmpty" validate:"hostname_port"`
	RequestTimeout time.Duration `env:"PUSH_REQUEST_TIMEOUT" envDefault:"1s" validate:"gt=0"`
	TaskTimeout    time.Duration `env:"PUSH_TASK_TIMEOUT" envDefault:"2s" validate:"gtefield=RequestTimeout"`
	Retry          Retry         `envPrefix:"PUSH_"`
	RateLimit      RateLimit
	Breaker        Breaker
}

type Retry struct {
	MaxAttempts int           `env:"RETRY_MAX_ATTEMPTS" envDefault:"3" validate:"gt=0"`
	Initial     time.Duration `env:"BACKOFF_INITIAL" envDefault:"100ms" validate:"gt=0"`
	Max         time.Duration `env:"BACKOFF_MAX" envDefault:"2s" validate:"gtefield=Initial"`
	Multiplier  float64       `env:"BACKOFF_MULTIPLIER" envDefault:"2.0" validate:"gte=1"`
	Jitter      float64       `env:"BACKOFF_JITTER" envDefault:"0.2" validate:"gte=0,lte=1"`
}

type RateLimit struct {
	RPS   float64 `env:"PUSH_RATE_LIMIT_RPS" envDefault:"20" validate:"gt=0"`
	Burst int     `env:"PUSH_RATE_LIMIT_BURST" envDefault:"40" validate:"gt=0"`
}

type Breaker struct {
	FailureThreshold int           `env:"PUSH_BREAKER_FAILURES" envDefault:"10" validate:"gt=0"`
	SuccessThreshold int           `env:"PUSH_BREAKER_SUCCESSES" envDefault:"2" validate:"gt=0"`
	OpenTimeout      time.Duration `env:"PUSH_BREAKER_OPEN_TIMEOUT" envDefault:"10s" validate:"gt=0"`
}

type Outbox struct {
	PollInterval time.Duration `env:"OUTBOX_POLL_INTERVAL" envDefault:"1s" validate:"gt=0"`
	BatchSize    int           `env:"OUTBOX_BATCH_SIZE" envDefault:"100" validate:"gt=0"`
}

type HTTP struct {
	Addr              string        `env:"HTTP_ADDR,required,notEmpty"`
	ReadTimeout       time.Duration `env:"HTTP_READ_TIMEOUT" envDefault:"10s" validate:"gt=0"`
	ReadHeaderTimeout time.Duration `env:"HTTP_READ_HEADER_TIMEOUT" envDefault:"5s" validate:"gt=0"`
	WriteTimeout      time.Duration `env:"HTTP_WRITE_TIMEOUT" envDefault:"15s" validate:"gt=0"`
	IdleTimeout       time.Duration `env:"HTTP_IDLE_TIMEOUT" envDefault:"60s" validate:"gt=0"`
}

type DB struct {
	URL             string        `env:"DATABASE_URL,required,notEmpty"`
	MaxConns        int32         `env:"DATABASE_MAX_CONNS,required,notEmpty" validate:"gte=0"`
	MinConns        int32         `env:"DATABASE_MIN_CONNS,required,notEmpty" validate:"gte=0,ltefield=MaxConns"`
	MaxConnLifetime time.Duration `env:"DATABASE_MAX_CONN_LIFETIME,required,notEmpty" validate:"gt=0"`
	ConnectTimeout  time.Duration `env:"DATABASE_CONNECT_TIMEOUT,required,notEmpty" validate:"gt=0"`
	QueryTimeout    time.Duration `env:"DATABASE_QUERY_TIMEOUT,required,notEmpty" validate:"gt=0"`
}

type Telemetry struct {
	ServiceName string `env:"OTEL_SERVICE_NAME" envDefault:"trip-service"`
	Endpoint    string `env:"OTEL_EXPORTER_OTLP_ENDPOINT,required,notEmpty"`
	Protocol    string `env:"OTEL_EXPORTER_OTLP_PROTOCOL" envDefault:"http/protobuf" validate:"oneof=http/protobuf"`
}

func Load() (Config, error) {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}

	if err := validate(cfg); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}

	cfg.Telemetry.Endpoint = strings.TrimRight(cfg.Telemetry.Endpoint, "/")

	return cfg, nil
}

func validate(cfg Config) error {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		if prefix := f.Tag.Get("envPrefix"); prefix != "" {
			return prefix
		}

		name, _, _ := strings.Cut(f.Tag.Get("env"), ",")

		return name
	})

	err := v.Struct(cfg)

	fieldErrs, ok := errors.AsType[validator.ValidationErrors](err)
	if !ok {
		return err
	}

	errs := make([]error, 0, len(fieldErrs))
	for _, fe := range fieldErrs {
		errs = append(errs, fmt.Errorf("%s must satisfy %s %s", variable(fe), fe.Tag(), fe.Param()))
	}

	return errors.Join(errs...)
}

func variable(fe validator.FieldError) string {
	path := strings.Split(fe.Namespace(), ".")
	if prefix := path[len(path)-2]; strings.HasSuffix(prefix, "_") {
		return prefix + fe.Field()
	}

	return fe.Field()
}
