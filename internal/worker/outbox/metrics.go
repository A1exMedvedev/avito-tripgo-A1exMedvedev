package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const (
	meterName = "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/worker/outbox"

	resultOK    = "ok"
	resultError = "error"
)

var ageBuckets = []float64{0.1, 0.5, 1, 2.5, 5, 10, 30, 60, 300, 900, 3600}

type workerMetrics struct {
	published metric.Int64Counter
	age       metric.Float64Histogram
}

func newWorkerMetrics(mp metric.MeterProvider, countPending func(ctx context.Context) (int64, error), log logger) (*workerMetrics, error) {
	meter := mp.Meter(meterName)

	published, err := meter.Int64Counter("tripgo.outbox.published",
		metric.WithUnit("{event}"),
		metric.WithDescription("Number of attempts to publish an outbox event by result"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.outbox.published: %w", err)
	}

	age, err := meter.Float64Histogram("tripgo.outbox.age",
		metric.WithUnit("s"),
		metric.WithDescription("Age of the oldest unpublished outbox event"),
		metric.WithExplicitBucketBoundaries(ageBuckets...),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.outbox.age: %w", err)
	}

	_, err = meter.Int64ObservableGauge("tripgo.outbox.pending",
		metric.WithUnit("{event}"),
		metric.WithDescription("Number of outbox events waiting for publication"),
		metric.WithInt64Callback(func(ctx context.Context, o metric.Int64Observer) error {
			pending, err := countPending(ctx)
			if err != nil {
				log.WarnContext(ctx, "count pending outbox events failed", slog.Any("error", err))
				return nil
			}

			o.Observe(pending)

			return nil
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.outbox.pending: %w", err)
	}

	return &workerMetrics{published: published, age: age}, nil
}

func (m *workerMetrics) publishedEvents(ctx context.Context, result string, n int) {
	if n > 0 {
		m.published.Add(ctx, int64(n), metric.WithAttributes(attribute.String("result", result)))
	}
}

func (m *workerMetrics) oldestAge(ctx context.Context, age time.Duration) {
	m.age.Record(ctx, age.Seconds())
}
