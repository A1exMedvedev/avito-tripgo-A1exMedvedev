package breaker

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
	meterName = "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/breaker"

	stateClosed   = "closed"
	stateOpen     = "open"
	stateHalfOpen = "half-open"
)

var ErrOpen = errors.New("circuit breaker is open")

type Outcome int

const (
	Success Outcome = iota
	Failure
	Ignored
)

type Config struct {
	FailureThreshold int
	SuccessThreshold int
	OpenTimeout      time.Duration
}

type Breaker struct {
	operation   string
	cfg         Config
	transitions metric.Int64Counter
	log         logger

	mu         sync.Mutex
	state      string
	generation uint64
	openedAt   time.Time
	failures   int
	successes  int
	probes     int
}

func New(operation string, cfg Config, mp metric.MeterProvider, log logger) (*Breaker, error) {
	transitions, err := mp.Meter(meterName).Int64Counter("tripgo.breaker.transitions",
		metric.WithUnit("{transition}"),
		metric.WithDescription("Number of circuit breaker transitions by the state it moved to"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.breaker.transitions: %w", err)
	}

	return &Breaker{operation: operation, cfg: cfg, transitions: transitions, log: log, state: stateClosed}, nil
}

func (b *Breaker) Do(ctx context.Context, judge func(err error) Outcome, fn func(ctx context.Context) error) error {
	generation, err := b.acquire(ctx)
	if err != nil {
		return err
	}

	err = fn(ctx)
	b.report(ctx, generation, judge(err))

	return err
}

func (b *Breaker) acquire(ctx context.Context) (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == stateOpen {
		if time.Since(b.openedAt) < b.cfg.OpenTimeout {
			return 0, ErrOpen
		}

		b.moveTo(ctx, stateHalfOpen)
	}

	if b.state == stateHalfOpen {
		if b.successes+b.probes >= b.cfg.SuccessThreshold {
			return 0, ErrOpen
		}

		b.probes++
	}

	return b.generation, nil
}

func (b *Breaker) report(ctx context.Context, generation uint64, outcome Outcome) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if generation != b.generation {
		return
	}

	if b.state == stateHalfOpen {
		b.probes--
	}

	switch outcome {
	case Success:
		b.failures = 0
		b.successes++

		if b.state == stateHalfOpen && b.successes >= b.cfg.SuccessThreshold {
			b.moveTo(ctx, stateClosed)
		}
	case Failure:
		b.failures++

		if b.state == stateHalfOpen || b.failures >= b.cfg.FailureThreshold {
			b.openedAt = time.Now()
			b.moveTo(ctx, stateOpen)
		}
	case Ignored:
	}
}

func (b *Breaker) moveTo(ctx context.Context, state string) {
	log := b.log.InfoContext
	if state == stateOpen {
		log = b.log.WarnContext
	}

	log(ctx, "circuit breaker changed state",
		slog.String("operation", b.operation),
		slog.String("from", b.state),
		slog.String("to", state),
	)
	b.transitions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("operation", b.operation),
		attribute.String("state", state),
	))

	b.state = state
	b.generation++
	b.failures = 0
	b.successes = 0
	b.probes = 0
}
