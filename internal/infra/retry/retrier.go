package retry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const (
	meterName = "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"

	outcomeRetry     = "retry"
	outcomeSuccess   = "success"
	outcomeExhausted = "exhausted"
)

type Decision struct {
	Retry bool
	After time.Duration
}

type Retrier struct {
	operation   string
	maxAttempts int
	backoff     *Backoff
	attempts    metric.Int64Counter
	log         logger
}

func New(operation string, maxAttempts int, backoff *Backoff, mp metric.MeterProvider, log logger) (*Retrier, error) {
	attempts, err := mp.Meter(meterName).Int64Counter("tripgo.retry.attempts",
		metric.WithUnit("{attempt}"),
		metric.WithDescription("Number of retries of outgoing calls and how they ended"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.retry.attempts: %w", err)
	}

	return &Retrier{operation: operation, maxAttempts: maxAttempts, backoff: backoff, attempts: attempts, log: log}, nil
}

func (r *Retrier) Do(ctx context.Context, decide func(err error) Decision, fn func(ctx context.Context) error) error {
	for attempt := 0; ; attempt++ {
		err := fn(ctx)
		if err == nil {
			if attempt > 0 {
				r.record(ctx, outcomeSuccess)
			}

			return nil
		}

		decision := decide(err)
		if !decision.Retry || errors.Is(ctx.Err(), context.Canceled) {
			return err
		}

		delay := r.backoff.Delay(attempt)
		if decision.After > 0 {
			delay = decision.After
		}

		if attempt+1 >= r.maxAttempts || !fitsDeadline(ctx, delay) {
			r.record(ctx, outcomeExhausted)
			return err
		}

		r.log.WarnContext(ctx, "outgoing call failed, retrying",
			slog.String("operation", r.operation),
			slog.Int("attempt", attempt+1),
			slog.Duration("retry_in", delay),
			slog.Any("error", err),
		)

		if waitErr := wait(ctx, delay); waitErr != nil {
			return fmt.Errorf("%w: retry interrupted: %w", err, waitErr)
		}

		r.record(ctx, outcomeRetry)
	}
}

func (r *Retrier) record(ctx context.Context, outcome string) {
	r.attempts.Add(ctx, 1, metric.WithAttributes(
		attribute.String("operation", r.operation),
		attribute.String("outcome", outcome),
	))
}

func fitsDeadline(ctx context.Context, delay time.Duration) bool {
	deadline, ok := ctx.Deadline()
	return !ok || time.Until(deadline) > delay
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
