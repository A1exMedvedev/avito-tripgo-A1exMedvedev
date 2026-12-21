package outbox

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

const batchSize = 2

var testNow = time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type fakeClock struct {
	ticks chan time.Time
}

func (c *fakeClock) Tick(time.Duration) (ticks <-chan time.Time, stop func()) {
	return c.ticks, func() {}
}

type fixture struct {
	worker  *Worker
	repo    *Mockrepository
	events  *Mockpublisher
	backoff *Mockbackoff
	log     *Mocklogger
	clock   *fakeClock
	reader  *sdkmetric.ManualReader
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	ctrl := gomock.NewController(t)
	f := &fixture{
		repo:    NewMockrepository(ctrl),
		events:  NewMockpublisher(ctrl),
		backoff: NewMockbackoff(ctrl),
		log:     NewMocklogger(ctrl),
		clock:   &fakeClock{ticks: make(chan time.Time)},
		reader:  sdkmetric.NewManualReader(),
	}

	f.log.EXPECT().InfoContext(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()

	tx := NewMocktxManager(ctrl)
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).
		AnyTimes()

	w, err := New(
		Config{PollInterval: time.Second, BatchSize: batchSize},
		f.repo, tx, f.events, f.backoff, f.clock,
		func() time.Time { return testNow },
		tracenoop.NewTracerProvider(),
		sdkmetric.NewMeterProvider(sdkmetric.WithReader(f.reader)),
		f.log,
	)
	require.NoError(t, err)

	f.worker = w

	return f
}

func pendingEvents(n int) []model.OutboxEvent {
	events := make([]model.OutboxEvent, n)
	for i := range events {
		events[i] = model.OutboxEvent{ID: uuid.New(), AggregateID: uuid.New(), Attempts: i}
	}

	return events
}

func TestWorker_PublishBatch(t *testing.T) {
	events := pendingEvents(2)
	oldest := testNow.Add(-90 * time.Second)

	tests := []struct {
		name          string
		setup         func(f *fixture)
		wantMore      bool
		wantPublished map[string]int64
		wantAge       float64
	}{
		{
			name: "полная пачка опубликована, есть смысл сразу взять следующую",
			setup: func(f *fixture) {
				f.repo.EXPECT().OldestPending(gomock.Any()).Return(&oldest, nil)
				f.repo.EXPECT().LockPending(gomock.Any(), testNow, batchSize).Return(events, nil)
				f.events.EXPECT().Publish(gomock.Any(), events).Return([]error{nil, nil})
				f.repo.EXPECT().MarkPublished(gomock.Any(), []uuid.UUID{events[0].ID, events[1].ID}, testNow).Return(nil)
			},
			wantMore:      true,
			wantPublished: map[string]int64{"ok": 2},
			wantAge:       90,
		},
		{
			name: "неудачное событие откладывается по backoff, остальные публикуются",
			setup: func(f *fixture) {
				f.repo.EXPECT().OldestPending(gomock.Any()).Return(&oldest, nil)
				f.repo.EXPECT().LockPending(gomock.Any(), testNow, batchSize).Return(events, nil)
				f.events.EXPECT().Publish(gomock.Any(), events).Return([]error{nil, assert.AnError})
				f.backoff.EXPECT().Delay(events[1].Attempts).Return(200 * time.Millisecond)
				f.repo.EXPECT().MarkFailed(gomock.Any(), events[1].ID, assert.AnError.Error(), testNow.Add(200*time.Millisecond)).Return(nil)
				f.repo.EXPECT().MarkPublished(gomock.Any(), []uuid.UUID{events[0].ID}, testNow).Return(nil)
				f.log.EXPECT().WarnContext(gomock.Any(), "outbox events were not published and are postponed", gomock.Any())
			},
			wantPublished: map[string]int64{"ok": 1, "error": 1},
			wantAge:       90,
		},
		{
			name: "событий нет, в брокер не ходим",
			setup: func(f *fixture) {
				f.repo.EXPECT().OldestPending(gomock.Any()).Return(nil, nil)
				f.repo.EXPECT().LockPending(gomock.Any(), testNow, batchSize).Return(nil, nil)
			},
			wantPublished: map[string]int64{},
		},
		{
			name: "ошибка бд при отметке, метрика успеха не растёт",
			setup: func(f *fixture) {
				f.repo.EXPECT().OldestPending(gomock.Any()).Return(&oldest, nil)
				f.repo.EXPECT().LockPending(gomock.Any(), testNow, batchSize).Return(events, nil)
				f.events.EXPECT().Publish(gomock.Any(), events).Return([]error{nil, nil})
				f.repo.EXPECT().MarkPublished(gomock.Any(), gomock.Any(), testNow).Return(assert.AnError)
				f.log.EXPECT().WarnContext(gomock.Any(), "publish outbox batch failed", gomock.Any())
			},
			wantPublished: map[string]int64{},
			wantAge:       90,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			tt.setup(f)

			assert.Equal(t, tt.wantMore, f.worker.publishBatch(context.Background()))

			f.repo.EXPECT().CountPending(gomock.Any()).Return(int64(7), nil)

			published, age, pending := f.metrics(t)
			assert.Equal(t, tt.wantPublished, published)
			assert.InDelta(t, tt.wantAge, age, 0)
			assert.Equal(t, int64(7), pending)
		})
	}
}

func TestWorker_TickDrainsAllFullBatches(t *testing.T) {
	f := newFixture(t)
	events := pendingEvents(3)
	drained := make(chan struct{})

	f.repo.EXPECT().OldestPending(gomock.Any()).Return(nil, nil).Times(2)
	gomock.InOrder(
		f.repo.EXPECT().LockPending(gomock.Any(), testNow, batchSize).Return(events[:2], nil),
		f.events.EXPECT().Publish(gomock.Any(), events[:2]).Return([]error{nil, nil}),
		f.repo.EXPECT().MarkPublished(gomock.Any(), gomock.Len(2), testNow).Return(nil),
		f.repo.EXPECT().LockPending(gomock.Any(), testNow, batchSize).Return(events[2:], nil),
		f.events.EXPECT().Publish(gomock.Any(), events[2:]).Return([]error{nil}),
		f.repo.EXPECT().MarkPublished(gomock.Any(), gomock.Len(1), testNow).DoAndReturn(func(context.Context, []uuid.UUID, time.Time) error {
			close(drained)
			return nil
		}),
	)

	f.worker.Start(context.Background())
	f.clock.ticks <- testNow
	<-drained

	require.NoError(t, f.worker.Stop(context.Background()))
}

func TestWorker_Stop(t *testing.T) {
	tests := []struct {
		name    string
		expired bool
		wantErr assert.ErrorAssertionFunc
	}{
		{
			name:    "текущая пачка дорабатывает до конца",
			wantErr: assert.NoError,
		},
		{
			name:    "время на остановку вышло, публикация отменяется",
			expired: true,
			wantErr: assert.Error,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			events := pendingEvents(1)
			entered := make(chan struct{})
			release := make(chan struct{})

			f.repo.EXPECT().OldestPending(gomock.Any()).Return(nil, nil)
			f.repo.EXPECT().LockPending(gomock.Any(), testNow, batchSize).Return(events, nil)
			f.events.EXPECT().Publish(gomock.Any(), events).DoAndReturn(func(ctx context.Context, _ []model.OutboxEvent) []error {
				close(entered)

				select {
				case <-release:
					return []error{nil}
				case <-ctx.Done():
					return []error{ctx.Err()}
				}
			})

			stopCtx, cancel := context.WithCancel(context.Background())
			defer cancel()

			if tt.expired {
				f.backoff.EXPECT().Delay(0).Return(time.Second)
				f.repo.EXPECT().MarkFailed(gomock.Any(), events[0].ID, context.Canceled.Error(), gomock.Any()).Return(context.Canceled)
				f.log.EXPECT().WarnContext(gomock.Any(), "publish outbox batch failed", gomock.Any())
			} else {
				f.repo.EXPECT().MarkPublished(gomock.Any(), []uuid.UUID{events[0].ID}, testNow).Return(nil)
			}

			f.worker.Start(context.Background())
			f.clock.ticks <- testNow
			<-entered

			if tt.expired {
				cancel()
			} else {
				close(release)
			}

			tt.wantErr(t, f.worker.Stop(stopCtx))
		})
	}
}

func (f *fixture) metrics(t *testing.T) (published map[string]int64, age float64, pending int64) {
	t.Helper()

	var rm metricdata.ResourceMetrics
	require.NoError(t, f.reader.Collect(context.Background(), &rm))

	published = map[string]int64{}

	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, point := range data.DataPoints {
					value, _ := point.Attributes.Value(attribute.Key("result"))
					published[value.AsString()] = point.Value
				}
			case metricdata.Histogram[float64]:
				age = data.DataPoints[0].Sum
			case metricdata.Gauge[int64]:
				pending = data.DataPoints[0].Value
			}
		}
	}

	return published, age, pending
}
