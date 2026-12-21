package kafka

import (
	"context"
	"time"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

type (
	handler interface {
		Handle(ctx context.Context, m model.Message) error
	}

	retrier interface {
		Do(ctx context.Context, decide func(err error) retry.Decision, fn func(ctx context.Context) error) error
	}

	backoff interface {
		Delay(attempt int) time.Duration
	}

	logger interface {
		WarnContext(ctx context.Context, msg string, args ...any)
		ErrorContext(ctx context.Context, msg string, args ...any)
	}
)
