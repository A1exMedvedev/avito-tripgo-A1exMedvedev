package kafka

import (
	"context"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

type (
	handler interface {
		Handle(ctx context.Context, m model.Message) error
	}

	logger interface {
		WarnContext(ctx context.Context, msg string, args ...any)
		ErrorContext(ctx context.Context, msg string, args ...any)
	}
)
