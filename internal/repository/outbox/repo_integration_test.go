//go:build integration

package outbox_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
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
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/config"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/clock"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/kafka"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/postgres"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/postgres/transaction"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/telemetry"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/producer/tripevents"
	outboxrepo "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/repository/outbox"
	triprepo "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/repository/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/usecase/trip/finish"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/worker/outbox"
)

const (
	migrationsDir = "../../../migrations"
	timeout       = 5 * time.Second
	eventually    = 30 * time.Second
	pollEvery     = 20 * time.Millisecond

	unreachableBroker = "127.0.0.1:1"
)

var (
	testPool *pgxpool.Pool
	txm      *transaction.Manager
	trips    *triprepo.Repo
	repo     *outboxrepo.Repo
	broker   string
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

	broker, err = rp.KafkaSeedBroker(ctx)
	if err != nil {
		log.Printf("seed broker: %v", err)
		return 1
	}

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

	txm = transaction.NewManager(testPool, pgx.ReadCommitted, timeout)
	trips = triprepo.New(txm, timeout)
	repo = outboxrepo.New(txm, timeout)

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

func TestFinish_EventIsSavedInSameTransaction(t *testing.T) {
	tests := []struct {
		name       string
		saveErr    error
		wantErr    assert.ErrorAssertionFunc
		wantStatus trip.Status
		wantEvents int64
	}{
		{
			name:       "поездка завершена, событие ждёт публикации",
			wantErr:    assert.NoError,
			wantStatus: trip.StatusCompleted,
			wantEvents: 1,
		},
		{
			name:       "ошибка после записи события откатывает и событие, и завершение",
			saveErr:    errors.New("outbox failed"),
			wantErr:    assert.Error,
			wantStatus: trip.StatusActive,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			cleanOutbox(t)

			metrics, err := telemetry.NewTripMetrics(metricnoop.NewMeterProvider())
			require.NoError(t, err)

			created := createTrip(t)
			recorder := tripevents.NewRecorder(failAfterSave{err: tt.saveErr}, uuid.NewV7, now)

			_, err = finish.New(trips, txm, metrics, recorder, slog.New(slog.DiscardHandler), now).Do(ctx, created.ID)
			tt.wantErr(t, err)

			got, err := trips.Fetch(ctx, created.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantStatus, got.Status)
			assert.Equal(t, tt.wantEvents, countPending(t))
		})
	}
}

func TestRepo_LockPendingKeepsOrderWithinTrip(t *testing.T) {
	ctx := context.Background()
	cleanOutbox(t)

	first := newEvent(uuid.New(), now().Add(-2*time.Second))
	second := newEvent(first.AggregateID, now().Add(-time.Second))
	other := newEvent(uuid.New(), now().Add(-time.Second))

	for _, e := range []model.OutboxEvent{second, first, other} {
		require.NoError(t, repo.Save(ctx, e))
	}

	assert.ElementsMatch(t, []uuid.UUID{first.ID, other.ID}, lockPending(t), "второе событие поездки ждёт первое")

	require.NoError(t, repo.MarkFailed(ctx, first.ID, "broker is down", now().Add(time.Hour)))
	assert.Equal(t, []uuid.UUID{other.ID}, lockPending(t), "отложенное событие не пропускает вперёд следующее")

	require.NoError(t, repo.MarkPublished(ctx, []uuid.UUID{first.ID, other.ID}, now()))
	assert.Equal(t, []uuid.UUID{second.ID}, lockPending(t))
}

func TestWorker_BrokerFailureDoesNotLoseEvent(t *testing.T) {
	ctx := context.Background()
	cleanOutbox(t)

	topic := createTopic(t)
	event := newEvent(uuid.New(), now())
	require.NoError(t, repo.Save(ctx, event))

	stop := startWorker(t, unreachableBroker, topic)

	require.Eventually(t, func() bool { return attempts(t, event.ID) >= 2 }, eventually, pollEvery, "публикация повторяется")
	stop()

	var lastError *string
	require.NoError(t, testPool.QueryRow(ctx, "SELECT last_error FROM outbox_events WHERE id = $1", event.ID).Scan(&lastError))
	assert.NotNil(t, lastError)
	assert.Equal(t, int64(1), countPending(t), "событие осталось в outbox")

	startWorker(t, broker, topic)

	require.Eventually(t, func() bool { return countPending(t) == 0 }, eventually, pollEvery, "брокер вернулся, событие ушло")
	assert.Equal(t, []string{event.ID.String()}, publishedIDs(t, topic, 1))
}

func TestWorker_TwoReplicasPublishEachEventOnce(t *testing.T) {
	const total = 200

	ctx := context.Background()
	cleanOutbox(t)

	topic := createTopic(t)
	want := make([]string, 0, total)

	for range total {
		event := newEvent(uuid.New(), now())
		require.NoError(t, repo.Save(ctx, event))

		want = append(want, event.ID.String())
	}

	startWorker(t, broker, topic)
	startWorker(t, broker, topic)

	require.Eventually(t, func() bool { return countPending(t) == 0 }, eventually, pollEvery)
	assert.ElementsMatch(t, want, publishedIDs(t, topic, total))
}

type failAfterSave struct {
	err error
}

func (s failAfterSave) Save(ctx context.Context, e model.OutboxEvent) error {
	return errors.Join(repo.Save(ctx, e), s.err)
}

func createTopic(t *testing.T) string {
	t.Helper()

	client, err := kgo.NewClient(kgo.SeedBrokers(broker))
	require.NoError(t, err)
	defer client.Close()

	topic := uuid.NewString()

	resp, err := kadm.NewClient(client).CreateTopics(context.Background(), 3, 1, nil, topic)
	require.NoError(t, err)
	require.NoError(t, resp.Error())

	return topic
}

func startWorker(t *testing.T, seed, topic string) (stop func()) {
	t.Helper()

	discard := slog.New(slog.DiscardHandler)
	mp, tp := metricnoop.NewMeterProvider(), tracenoop.NewTracerProvider()
	backoff := retry.NewBackoff(
		retry.BackoffConfig{Initial: 10 * time.Millisecond, Max: 100 * time.Millisecond, Multiplier: 2},
		func() float64 { return 0 },
	)

	retrier, err := retry.New("kafka.publish", 1, backoff, mp, discard)
	require.NoError(t, err)

	producer, err := kafka.NewProducer(
		kafka.ProducerConfig{Brokers: []string{seed}, RequestTimeout: time.Second, PublishTimeout: time.Second}, retrier, tp, mp,
	)
	require.NoError(t, err)

	metrics, err := telemetry.NewTripMetrics(mp)
	require.NoError(t, err)

	w, err := outbox.New(
		outbox.Config{PollInterval: pollEvery, BatchSize: 10},
		repo, txm, tripevents.NewPublisher(producer, topic, metrics), backoff, clock.Real{}, now, tp, mp, discard,
	)
	require.NoError(t, err)

	w.Start(context.Background())

	stopped := false
	stop = func() {
		if stopped {
			return
		}

		stopped = true

		assert.NoError(t, w.Stop(context.Background()))
		producer.Close()
	}
	t.Cleanup(stop)

	return stop
}

func publishedIDs(t *testing.T, topic string, atLeast int) []string {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), eventually)
	defer cancel()

	client, err := kgo.NewClient(kgo.SeedBrokers(broker), kgo.ConsumeTopics(topic), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	require.NoError(t, err)
	defer client.Close()

	offsets, err := kadm.NewClient(client).ListEndOffsets(ctx, topic)
	require.NoError(t, err)

	total := 0
	offsets.Each(func(o kadm.ListedOffset) { total += int(o.Offset) })
	require.GreaterOrEqual(t, total, atLeast)

	var ids []string
	for len(ids) < total {
		fetches := client.PollFetches(ctx)
		require.NoError(t, fetches.Err())

		fetches.EachRecord(func(r *kgo.Record) {
			for _, h := range r.Headers {
				if h.Key == "event_id" {
					ids = append(ids, string(h.Value))
				}
			}
		})
	}

	return ids
}

func createTrip(t *testing.T) trip.Trip {
	t.Helper()

	created := trip.Trip{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		DriverID:  uuid.New(),
		Price:     1450,
		Status:    trip.StatusActive,
		StartedAt: now(),
	}
	require.NoError(t, trips.Save(context.Background(), created))

	return created
}

func newEvent(tripID uuid.UUID, createdAt time.Time) model.OutboxEvent {
	return model.OutboxEvent{
		ID:            uuid.New(),
		AggregateType: "trip",
		AggregateID:   tripID,
		EventType:     tripevents.EventTypeTripCompleted,
		Payload:       []byte(`{}`),
		CreatedAt:     createdAt,
	}
}

func lockPending(t *testing.T) []uuid.UUID {
	t.Helper()

	events, err := repo.LockPending(context.Background(), now(), 10)
	require.NoError(t, err)

	ids := make([]uuid.UUID, 0, len(events))
	for _, e := range events {
		ids = append(ids, e.ID)
	}

	return ids
}

func countPending(t *testing.T) int64 {
	t.Helper()

	count, err := repo.CountPending(context.Background())
	require.NoError(t, err)

	return count
}

func attempts(t *testing.T, id uuid.UUID) int {
	t.Helper()

	var n int
	require.NoError(t, testPool.QueryRow(context.Background(), "SELECT attempts FROM outbox_events WHERE id = $1", id).Scan(&n))

	return n
}

func cleanOutbox(t *testing.T) {
	t.Helper()

	_, err := testPool.Exec(context.Background(), "TRUNCATE outbox_events")
	require.NoError(t, err)
}

func now() time.Time {
	return time.Now().UTC().Truncate(time.Microsecond)
}
