package telemetry

import (
	"context"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/telemetry"

type TripMetrics struct {
	created          metric.Int64Counter
	completed        metric.Int64Counter
	positionsSaved   metric.Int64Counter
	eventsPublished  metric.Int64Counter
	commandsConsumed metric.Int64Counter
}

func NewTripMetrics(mp metric.MeterProvider) (*TripMetrics, error) {
	meter := mp.Meter(meterName)

	created, err := meter.Int64Counter("tripgo.trips.created",
		metric.WithUnit("{trip}"),
		metric.WithDescription("Number of created trips"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.trips.created: %w", err)
	}

	completed, err := meter.Int64Counter("tripgo.trips.completed",
		metric.WithUnit("{trip}"),
		metric.WithDescription("Number of completed trips"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.trips.completed: %w", err)
	}

	positionsSaved, err := meter.Int64Counter("tripgo.positions.saved",
		metric.WithUnit("{position}"),
		metric.WithDescription("Number of saved trip positions"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.positions.saved: %w", err)
	}

	eventsPublished, err := meter.Int64Counter("tripgo.events.published",
		metric.WithUnit("{event}"),
		metric.WithDescription("Number of published events by result"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.events.published: %w", err)
	}

	commandsConsumed, err := meter.Int64Counter("tripgo.commands.consumed",
		metric.WithUnit("{command}"),
		metric.WithDescription("Number of consumed commands by processing result"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.commands.consumed: %w", err)
	}

	return &TripMetrics{
		created:          created,
		completed:        completed,
		positionsSaved:   positionsSaved,
		eventsPublished:  eventsPublished,
		commandsConsumed: commandsConsumed,
	}, nil
}

func (m *TripMetrics) TripCreated(ctx context.Context) {
	m.created.Add(ctx, 1)
}

func (m *TripMetrics) TripCompleted(ctx context.Context) {
	m.completed.Add(ctx, 1)
}

func (m *TripMetrics) PositionSaved(ctx context.Context) {
	m.positionsSaved.Add(ctx, 1)
}

func (m *TripMetrics) EventPublished(ctx context.Context, eventType, result string) {
	m.eventsPublished.Add(ctx, 1, metric.WithAttributes(
		attribute.String("event_type", eventType),
		attribute.String("result", result),
	))
}

func (m *TripMetrics) CommandConsumed(ctx context.Context, result string) {
	m.commandsConsumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func RegisterActiveTrips(mp metric.MeterProvider, countActive func(ctx context.Context) (int64, error), log *slog.Logger) error {
	_, err := mp.Meter(meterName).Int64ObservableGauge("tripgo.trips.active",
		metric.WithUnit("{trip}"),
		metric.WithDescription("Number of trips in the active status"),
		metric.WithInt64Callback(func(ctx context.Context, o metric.Int64Observer) error {
			active, err := countActive(ctx)
			if err != nil {
				log.WarnContext(ctx, "count active trips failed", slog.Any("error", err))
				return nil
			}

			o.Observe(active)

			return nil
		}),
	)
	if err != nil {
		return fmt.Errorf("create tripgo.trips.active: %w", err)
	}

	return nil
}
