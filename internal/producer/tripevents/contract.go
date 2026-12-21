//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package tripevents

import (
	"context"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

type (
	outbox interface {
		Save(ctx context.Context, e model.OutboxEvent) error
	}

	producer interface {
		PublishBatch(ctx context.Context, messages []model.Message) []error
	}

	metrics interface {
		EventPublished(ctx context.Context, eventType, result string)
	}
)
