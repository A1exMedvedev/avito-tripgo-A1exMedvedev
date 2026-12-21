//go:build integration

package tripcommands_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"math/rand/v2"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/modules/redpanda"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/config"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/consumer/tripcommands"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/kafka"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/postgres"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/postgres/transaction"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/telemetry"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
	triprepo "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/repository/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/service/idempotency"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/usecase/trip/create"
)

const (
	migrationsDir = "../../../migrations"
	timeout       = 5 * time.Second
)

var (
	testPool *pgxpool.Pool
	brokers  []string
)

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	ctx := context.Background()

	pg, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithDatabase("tripgo"),
		tcpostgres.WithUsername("tripgo"),
		tcpostgres.WithPassword("tripgo"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(time.Minute),
		),
	)
	if err != nil {
		log.Printf("start postgres: %v", err)
		return 1
	}

	defer func() {
		if err := testcontainers.TerminateContainer(pg); err != nil {
			log.Printf("terminate postgres: %v", err)
		}
	}()

	rp, err := redpanda.Run(ctx, "docker.redpanda.com/redpandadata/redpanda:v24.2.18")
	if err != nil {
		log.Printf("start redpanda: %v", err)
		return 1
	}

	defer func() {
		if err := testcontainers.TerminateContainer(rp); err != nil {
			log.Printf("terminate redpanda: %v", err)
		}
	}()

	seed, err := rp.KafkaSeedBroker(ctx)
	if err != nil {
		log.Printf("seed broker: %v", err)
		return 1
	}

	brokers = []string{seed}

	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		log.Printf("connection string: %v", err)
		return 1
	}

	if err := migrate(dsn); err != nil {
		log.Printf("migrate: %v", err)
		return 1
	}

	testPool, err = postgres.NewPool(ctx, config.DB{
		URL:             dsn,
		MaxConns:        10,
		MinConns:        1,
		MaxConnLifetime: time.Minute,
		ConnectTimeout:  timeout,
		QueryTimeout:    timeout,
	}, tracenoop.NewTracerProvider(), metricnoop.NewMeterProvider())
	if err != nil {
		log.Printf("create pool: %v", err)
		return 1
	}
	defer testPool.Close()

	return m.Run()
}

func migrate(dsn string) error {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer db.Close()

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set dialect: %w", err)
	}

	goose.SetLogger(goose.NopLogger())

	return goose.Up(db, migrationsDir)
}

func TestConsumer_CommandFromTopicCreatesTripOnce(t *testing.T) {
	ctx := context.Background()
	topic, dlqTopic := createTopic(t, 3), createTopic(t, 1)
	log := slog.New(slog.DiscardHandler)

	metrics, err := telemetry.NewTripMetrics(metricnoop.NewMeterProvider())
	require.NoError(t, err)

	txm := transaction.NewManager(testPool, pgx.ReadCommitted, timeout)
	trips := triprepo.New(txm, timeout)
	now := func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
	uc := create.New(trips, idempotency.New(trips, time.Hour), txm, metrics, log, now, uuid.NewV7)

	backoff := retry.NewBackoff(retry.BackoffConfig{Initial: 100 * time.Millisecond, Max: time.Second, Multiplier: 2}, rand.Float64)
	producer := newProducer(t, backoff)

	consumer, err := kafka.NewConsumer(
		kafka.ConsumerConfig{Brokers: brokers, Topic: topic, Group: topic, RequestTimeout: timeout},
		tripcommands.New(uc, producer, dlqTopic, metrics, log, now),
		backoff,
		tracenoop.NewTracerProvider(),
		metricnoop.NewMeterProvider(),
		log,
	)
	require.NoError(t, err)

	consumer.Start(ctx)
	t.Cleanup(func() { assert.NoError(t, consumer.Stop(ctx)) })

	driverID := uuid.New()
	markerDriverID := uuid.New()
	commandID := uuid.New()

	valid := command(commandID, driverID)
	broken := `{"command_id": "not-a-uuid"`
	marker := command(uuid.New(), markerDriverID)

	for _, value := range []string{valid, valid, broken, marker} {
		require.NoError(t, produce(ctx, topic, driverID.String(), value))
	}

	require.Eventually(t, func() bool { return countTrips(t, markerDriverID) == 1 }, 30*time.Second, 100*time.Millisecond,
		"команда после битого сообщения обработана: партиция не заблокирована")

	assert.Equal(t, 1, countTrips(t, driverID), "повторная доставка того же command_id не создала вторую поездку")

	dead := consumeOne(t, dlqTopic)
	assert.Equal(t, broken, string(dead.Value))
	assert.Equal(t, driverID.String(), string(dead.Key))

	headers := map[string]string{}
	for _, h := range dead.Headers {
		headers[h.Key] = string(h.Value)
	}

	assert.Equal(t, tripcommands.ReasonInvalidMessage, headers["dlq.reason"])
	assert.NotEmpty(t, headers["dlq.error"])
	assert.Equal(t, topic, headers["dlq.original_topic"])
	assert.NotEmpty(t, headers["dlq.original_partition"])
	assert.NotEmpty(t, headers["dlq.original_offset"])
	assert.NotEmpty(t, headers["dlq.occurred_at"])
}

func TestConsumer_DLQUnavailable_OffsetNotCommittedUntilRecovered(t *testing.T) {
	ctx := context.Background()
	topic, dlqTopic := createTopic(t, 1), createTopic(t, 1)
	log := slog.New(slog.DiscardHandler)

	metrics, err := telemetry.NewTripMetrics(metricnoop.NewMeterProvider())
	require.NoError(t, err)

	txm := transaction.NewManager(testPool, pgx.ReadCommitted, timeout)
	trips := triprepo.New(txm, timeout)
	now := func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
	uc := create.New(trips, idempotency.New(trips, time.Hour), txm, metrics, log, now, uuid.NewV7)

	backoff := retry.NewBackoff(retry.BackoffConfig{Initial: 100 * time.Millisecond, Max: time.Second, Multiplier: 2}, rand.Float64)
	producer := newProducer(t, backoff)

	dlq := &flakyProducer{next: producer}
	dlq.failing.Store(true)

	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { assert.NoError(t, mp.Shutdown(ctx)) })

	consumer, err := kafka.NewConsumer(
		kafka.ConsumerConfig{Brokers: brokers, Topic: topic, Group: topic, RequestTimeout: timeout},
		tripcommands.New(uc, dlq, dlqTopic, metrics, log, now),
		backoff,
		tracenoop.NewTracerProvider(),
		mp,
		log,
	)
	require.NoError(t, err)

	consumer.Start(ctx)
	t.Cleanup(func() { assert.NoError(t, consumer.Stop(ctx)) })

	driverID := uuid.New()
	broken := `{"command_id": "not-a-uuid"`

	require.NoError(t, produce(ctx, topic, driverID.String(), broken))
	require.NoError(t, produce(ctx, topic, driverID.String(), command(uuid.New(), driverID)))

	require.Eventually(t, func() bool { return dlq.attempts.Load() >= 2 }, 30*time.Second, 100*time.Millisecond,
		"запись в DLQ повторяется")

	assert.Equal(t, int64(2), consumerLag(t, reader), "оффсет битого сообщения не закоммичен, лаг виден в метрике")
	assert.Equal(t, 0, countTrips(t, driverID), "следующая команда партиции ждёт битое сообщение")

	dlq.failing.Store(false)

	require.Eventually(t, func() bool { return countTrips(t, driverID) == 1 }, 30*time.Second, 100*time.Millisecond,
		"после восстановления DLQ партиция продолжила работу без рестарта")
	require.Eventually(t, func() bool { return consumerLag(t, reader) == 0 }, 30*time.Second, 100*time.Millisecond)

	assert.Equal(t, broken, string(consumeOne(t, dlqTopic).Value))
}

func createTopic(t *testing.T, partitions int32) string {
	t.Helper()

	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	require.NoError(t, err)
	defer client.Close()

	topic := uuid.NewString()

	resp, err := kadm.NewClient(client).CreateTopics(context.Background(), partitions, 1, nil, topic)
	require.NoError(t, err)
	require.NoError(t, resp.Error())

	return topic
}

func newProducer(t *testing.T, backoff *retry.Backoff) *kafka.Producer {
	t.Helper()

	retrier, err := retry.New("kafka.publish", 3, backoff, metricnoop.NewMeterProvider(), slog.New(slog.DiscardHandler))
	require.NoError(t, err)

	producer, err := kafka.NewProducer(
		kafka.ProducerConfig{Brokers: brokers, RequestTimeout: timeout, PublishTimeout: 3 * timeout},
		retrier,
		tracenoop.NewTracerProvider(),
		metricnoop.NewMeterProvider(),
	)
	require.NoError(t, err)
	t.Cleanup(producer.Close)

	return producer
}

type flakyProducer struct {
	next     *kafka.Producer
	failing  atomic.Bool
	attempts atomic.Int64
}

func (p *flakyProducer) Publish(ctx context.Context, m model.Message) error {
	p.attempts.Add(1)

	if p.failing.Load() {
		return errors.New("dlq is unavailable")
	}

	return p.next.Publish(ctx, m)
}

func consumerLag(t *testing.T, reader sdkmetric.Reader) int64 {
	t.Helper()

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))

	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if gauge, ok := m.Data.(metricdata.Gauge[int64]); ok && m.Name == "tripgo.consumer.lag" && len(gauge.DataPoints) == 1 {
				return gauge.DataPoints[0].Value
			}
		}
	}

	return -1
}

func command(commandID, driverID uuid.UUID) string {
	return fmt.Sprintf(`{
		"command_id": %q,
		"user_id": %q,
		"driver_id": %q,
		"start_point": {"latitude": 59.9398, "longitude": 30.3146},
		"end_point": {"latitude": 59.9290, "longitude": 30.3626},
		"price": 1450,
		"issued_at": "2026-08-24T12:00:00Z"
	}`, commandID, uuid.New(), driverID)
}

func produce(ctx context.Context, topic, key, value string) error {
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	if err != nil {
		return err
	}
	defer client.Close()

	return client.ProduceSync(ctx, &kgo.Record{Topic: topic, Key: []byte(key), Value: []byte(value)}).FirstErr()
}

func consumeOne(t *testing.T, topic string) *kgo.Record {
	t.Helper()

	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
	)
	require.NoError(t, err)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for {
		fetches := client.PollRecords(ctx, 1)
		require.NoError(t, ctx.Err(), "в DLQ ничего не пришло")

		if records := fetches.Records(); len(records) > 0 {
			return records[0]
		}
	}
}

func countTrips(t *testing.T, driverID uuid.UUID) int {
	t.Helper()

	var count int

	err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM trips WHERE driver_id = $1`, driverID).Scan(&count)
	require.NoError(t, err)

	return count
}
