package kafka

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

func TestDecide(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		wantRetry bool
	}{
		{name: "таймаут попытки ретраится", err: context.DeadlineExceeded, wantRetry: true},
		{name: "брокер не ответил за время доставки, ретраится", err: kgo.ErrRecordTimeout, wantRetry: true},
		{name: "у партиции нет лидера, ретраится", err: kerr.NotLeaderForPartition, wantRetry: true},
		{name: "сообщение слишком большое, повтор не поможет", err: kerr.MessageTooLarge},
		{name: "нет прав на топик, повтор не поможет", err: kerr.TopicAuthorizationFailed},
		{name: "отмена контекста не ретраится", err: context.Canceled},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.wantRetry, decide(fmt.Errorf("publish: %w", tt.err)).Retry)
		})
	}
}
