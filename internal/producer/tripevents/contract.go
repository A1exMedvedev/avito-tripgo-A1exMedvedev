//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package tripevents

import (
	"context"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

type (
	producer interface {
		Publish(ctx context.Context, m model.Message) error
	}

	metrics interface {
		EventPublished(ctx context.Context, eventType, result string)
	}
)
