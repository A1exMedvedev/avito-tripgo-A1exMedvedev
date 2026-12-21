package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const (
	meterName = "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/ratelimit"

	resultAllowed   = "allowed"
	resultThrottled = "throttled"
)

var ErrLimited = errors.New("outgoing rate limit exceeded")

type Limiter struct {
	operation string
	rps       float64
	burst     float64
	decisions metric.Int64Counter
	log       logger

	mu     sync.Mutex
	tokens float64
	last   time.Time
}

func New(operation string, rps float64, burst int, mp metric.MeterProvider, log logger) (*Limiter, error) {
	decisions, err := mp.Meter(meterName).Int64Counter("tripgo.ratelimit.decisions",
		metric.WithUnit("{call}"),
		metric.WithDescription("Number of outgoing calls the limiter allowed or throttled"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.ratelimit.decisions: %w", err)
	}

	return &Limiter{
		operation: operation,
		rps:       rps,
		burst:     float64(burst),
		decisions: decisions,
		log:       log,
		tokens:    float64(burst),
		last:      time.Now(),
	}, nil
}

func (l *Limiter) Wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	delay, ok := l.reserve(ctx)
	if ok && delay == 0 {
		l.record(ctx, resultAllowed)
		return nil
	}

	l.record(ctx, resultThrottled)
	l.log.WarnContext(ctx, "outgoing call throttled by rate limiter",
		slog.String("operation", l.operation),
		slog.Duration("delay", delay),
		slog.Bool("rejected", !ok),
	)

	if !ok {
		return fmt.Errorf("%w: next token in %s", ErrLimited, delay)
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		l.release()
		return ctx.Err()
	}
}

func (l *Limiter) reserve(ctx context.Context) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.refill()

	var delay time.Duration
	if l.tokens < 1 {
		delay = time.Duration((1 - l.tokens) / l.rps * float64(time.Second))
	}

	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
		return delay, false
	}

	l.tokens--

	return delay, true
}

func (l *Limiter) release() {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.refill()
	l.tokens = min(l.burst, l.tokens+1)
}

func (l *Limiter) refill() {
	now := time.Now()
	l.tokens = min(l.burst, l.tokens+now.Sub(l.last).Seconds()*l.rps)
	l.last = now
}

func (l *Limiter) record(ctx context.Context, result string) {
	l.decisions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("operation", l.operation),
		attribute.String("result", result),
	))
}
