package ratelimit_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/ratelimit"
)

const (
	allowed   = "allowed"
	throttled = "throttled"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestLimiter_Wait(t *testing.T) {
	const rps = 10

	tests := []struct {
		name          string
		burst         int
		idle          time.Duration
		calls         int
		window        time.Duration
		wantPassed    int64
		wantDecisions map[string]int64
	}{
		{
			name:          "при rps=10 за секунду проходит 10 запросов сверх начального токена",
			burst:         1,
			calls:         50,
			window:        time.Second + time.Millisecond,
			wantPassed:    11,
			wantDecisions: map[string]int64{allowed: 1, throttled: 49},
		},
		{
			name:          "burst проходит сразу, остальные отклоняются",
			burst:         5,
			calls:         20,
			window:        time.Millisecond,
			wantPassed:    5,
			wantDecisions: map[string]int64{allowed: 5, throttled: 15},
		},
		{
			name:          "после простоя накапливается не больше burst",
			burst:         5,
			idle:          time.Hour,
			calls:         20,
			window:        time.Millisecond,
			wantPassed:    5,
			wantDecisions: map[string]int64{allowed: 5, throttled: 15},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l, reader := newLimiter(t, rps, tt.burst)

				time.Sleep(tt.idle)

				ctx, cancel := context.WithTimeout(t.Context(), tt.window)
				defer cancel()

				var (
					passed atomic.Int64
					wg     sync.WaitGroup
				)

				for range tt.calls {
					wg.Go(func() {
						if err := l.Wait(ctx); err != nil {
							assert.ErrorIs(t, err, ratelimit.ErrLimited)
							return
						}

						passed.Add(1)
					})
				}
				wg.Wait()

				assert.Equal(t, tt.wantPassed, passed.Load())
				assert.Equal(t, tt.wantDecisions, decisions(t, reader))
			})
		})
	}
}

func TestLimiter_WaitDoesNotBlockWhenTokenIsBeyondDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _ := newLimiter(t, 1, 1)
		require.NoError(t, l.Wait(t.Context()))

		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()

		started := time.Now()

		require.ErrorIs(t, l.Wait(ctx), ratelimit.ErrLimited)
		assert.Zero(t, time.Since(started), "отказ сразу, без ожидания дедлайна")
	})
}

func TestLimiter_CanceledWaitReturnsToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _ := newLimiter(t, 1, 1)
		require.NoError(t, l.Wait(t.Context()))

		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(500*time.Millisecond, cancel)

		require.ErrorIs(t, l.Wait(ctx), context.Canceled)

		started := time.Now()

		require.NoError(t, l.Wait(t.Context()))
		assert.Equal(t, 500*time.Millisecond, time.Since(started), "отменённый вызов не потратил токен")
	})
}

func newLimiter(t *testing.T, rps float64, burst int) (*ratelimit.Limiter, *sdkmetric.ManualReader) {
	t.Helper()

	log := NewMocklogger(gomock.NewController(t))
	log.EXPECT().WarnContext(gomock.Any(), "outgoing call throttled by rate limiter", gomock.Any()).AnyTimes()

	reader := sdkmetric.NewManualReader()

	l, err := ratelimit.New("push", rps, burst, sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), log)
	require.NoError(t, err)

	return l, reader
}

func decisions(t *testing.T, reader *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))

	result := map[string]int64{}

	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			require.True(t, ok)

			for _, point := range sum.DataPoints {
				value, _ := point.Attributes.Value(attribute.Key("result"))
				result[value.AsString()] = point.Value
			}
		}
	}

	return result
}
