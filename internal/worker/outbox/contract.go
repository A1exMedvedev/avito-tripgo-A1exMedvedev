//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}
package outbox

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

type (
	repository interface {
		LockPending(ctx context.Context, now time.Time, limit int) ([]model.OutboxEvent, error)
		MarkPublished(ctx context.Context, ids []uuid.UUID, at time.Time) error
		MarkFailed(ctx context.Context, id uuid.UUID, reason string, nextAttemptAt time.Time) error
		CountPending(ctx context.Context) (int64, error)
		OldestPending(ctx context.Context) (*time.Time, error)
	}

	txManager interface {
		Do(ctx context.Context, fn func(ctx context.Context) error) error
	}

	publisher interface {
		Publish(ctx context.Context, events []model.OutboxEvent) []error
	}

	backoff interface {
		Delay(attempt int) time.Duration
	}

	clock interface {
		Tick(d time.Duration) (ticks <-chan time.Time, stop func())
	}

	logger interface {
		InfoContext(ctx context.Context, msg string, args ...any)
		WarnContext(ctx context.Context, msg string, args ...any)
	}
)
