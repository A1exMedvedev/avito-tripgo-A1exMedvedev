//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package tripcommands

import (
	"context"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

type (
	usecase interface {
		Do(ctx context.Context, in model.CreateTripInput) (model.CreateTripResult, error)
	}

	producer interface {
		Publish(ctx context.Context, m model.Message) error
	}

	metrics interface {
		CommandConsumed(ctx context.Context, result string)
	}

	logger interface {
		InfoContext(ctx context.Context, msg string, args ...any)
		WarnContext(ctx context.Context, msg string, args ...any)
		ErrorContext(ctx context.Context, msg string, args ...any)
	}
)
