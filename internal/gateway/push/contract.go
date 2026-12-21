//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package push

import (
	"context"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/breaker"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"
)

type (
	retrier interface {
		Do(ctx context.Context, decide func(err error) retry.Decision, fn func(ctx context.Context) error) error
	}

	limiter interface {
		Wait(ctx context.Context) error
	}

	circuitBreaker interface {
		Do(ctx context.Context, judge func(err error) breaker.Outcome, fn func(ctx context.Context) error) error
	}
)
