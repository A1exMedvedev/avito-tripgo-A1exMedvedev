package push

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"google.golang.org/grpc/metadata"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/breaker"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/ratelimit"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"
)

const retryAfterKey = "retry-after"

type Resilience struct {
	Retrier retrier
	Limiter limiter
	Breaker circuitBreaker
}

type retryAfterError struct {
	error

	after time.Duration
}

func (e *retryAfterError) Unwrap() error {
	return e.error
}

func (c *Client) attempt(ctx context.Context, fn func(ctx context.Context) error) error {
	return c.resilience.Breaker.Do(ctx, judge, func(ctx context.Context) error {
		if err := c.resilience.Limiter.Wait(ctx); err != nil {
			return err
		}

		return fn(ctx)
	})
}

func decide(err error) retry.Decision {
	if errors.Is(err, ErrUnavailable) || errors.Is(err, ErrDeadlineExceeded) {
		return retry.Decision{Retry: true}
	}

	if errors.Is(err, ErrRateLimited) {
		decision := retry.Decision{Retry: true}
		if limited, ok := errors.AsType[*retryAfterError](err); ok {
			decision.After = limited.after
		}

		return decision
	}

	return retry.Decision{}
}

func judge(err error) breaker.Outcome {
	switch {
	case err == nil, errors.Is(err, ErrRejected), errors.Is(err, ErrRateLimited):
		return breaker.Success
	case errors.Is(err, ratelimit.ErrLimited), errors.Is(err, ErrCanceled),
		errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return breaker.Ignored
	default:
		return breaker.Failure
	}
}

func retryAfter(mds ...metadata.MD) time.Duration {
	for _, md := range mds {
		for _, value := range md.Get(retryAfterKey) {
			if seconds, err := strconv.Atoi(value); err == nil {
				return time.Duration(seconds) * time.Second
			}

			if at, err := http.ParseTime(value); err == nil {
				return time.Until(at)
			}
		}
	}

	return 0
}
