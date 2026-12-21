package retry_test

import (
	"context"
	"errors"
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

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"
)

const (
	retried   = "retry"
	succeeded = "success"
	exhausted = "exhausted"
)

var (
	errTemporary = errors.New("temporary")
	errPermanent = errors.New("permanent")
	errLimited   = errors.New("limited")
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestRetrier_Do(t *testing.T) {
	tests := []struct {
		name         string
		budget       time.Duration
		cancelAfter  time.Duration
		results      []error
		wantErr      assert.ErrorAssertionFunc
		wantCalls    int
		wantElapsed  time.Duration
		wantOutcomes map[string]int64
	}{
		{
			name:         "успех с первой попытки, ретраев нет",
			results:      []error{nil},
			wantErr:      assert.NoError,
			wantCalls:    1,
			wantOutcomes: map[string]int64{},
		},
		{
			name:         "временная ошибка повторяется с растущей задержкой",
			results:      []error{errTemporary, errTemporary, nil},
			wantErr:      assert.NoError,
			wantCalls:    3,
			wantElapsed:  300 * time.Millisecond,
			wantOutcomes: map[string]int64{retried: 2, succeeded: 1},
		},
		{
			name:         "попытки исчерпаны, возвращается последняя ошибка",
			results:      []error{errTemporary, errTemporary, errTemporary},
			wantErr:      errorIs(errTemporary),
			wantCalls:    3,
			wantElapsed:  300 * time.Millisecond,
			wantOutcomes: map[string]int64{retried: 2, exhausted: 1},
		},
		{
			name:         "неретраибельная ошибка не повторяется",
			results:      []error{errPermanent},
			wantErr:      errorIs(errPermanent),
			wantCalls:    1,
			wantOutcomes: map[string]int64{},
		},
		{
			name:         "задержка из Retry-After используется вместо своей",
			results:      []error{errLimited, nil},
			wantErr:      assert.NoError,
			wantCalls:    2,
			wantElapsed:  time.Second,
			wantOutcomes: map[string]int64{retried: 1, succeeded: 1},
		},
		{
			name:         "пауза не помещается в бюджет, воркер не ждёт",
			budget:       500 * time.Millisecond,
			results:      []error{errLimited},
			wantErr:      errorIs(errLimited),
			wantCalls:    1,
			wantOutcomes: map[string]int64{exhausted: 1},
		},
		{
			name:         "отмена контекста прерывает ожидание",
			cancelAfter:  30 * time.Millisecond,
			results:      []error{errTemporary},
			wantErr:      errorIs(context.Canceled),
			wantCalls:    1,
			wantElapsed:  30 * time.Millisecond,
			wantOutcomes: map[string]int64{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				log := NewMocklogger(gomock.NewController(t))
				log.EXPECT().WarnContext(gomock.Any(), "outgoing call failed, retrying", gomock.Any()).AnyTimes()

				reader := sdkmetric.NewManualReader()
				backoff := retry.NewBackoff(config(0), func() float64 { return 0 })

				r, err := retry.New("push", 3, backoff, sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), log)
				require.NoError(t, err)

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				if tt.budget > 0 {
					ctx, cancel = context.WithTimeout(ctx, tt.budget)
					defer cancel()
				}

				if tt.cancelAfter > 0 {
					time.AfterFunc(tt.cancelAfter, cancel)
				}

				calls := 0
				started := time.Now()

				err = r.Do(ctx, decide, func(context.Context) error {
					calls++
					return tt.results[calls-1]
				})

				tt.wantErr(t, err)
				assert.Equal(t, tt.wantCalls, calls)
				assert.Equal(t, tt.wantElapsed, time.Since(started))
				assert.Equal(t, tt.wantOutcomes, outcomes(t, reader))
			})
		})
	}
}

func decide(err error) retry.Decision {
	switch {
	case errors.Is(err, errTemporary):
		return retry.Decision{Retry: true}
	case errors.Is(err, errLimited):
		return retry.Decision{Retry: true, After: time.Second}
	default:
		return retry.Decision{}
	}
}

func outcomes(t *testing.T, reader *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))

	result := map[string]int64{}

	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			require.True(t, ok)

			for _, point := range sum.DataPoints {
				value, _ := point.Attributes.Value(attribute.Key("outcome"))
				result[value.AsString()] = point.Value
			}
		}
	}

	return result
}

func errorIs(target error) assert.ErrorAssertionFunc {
	return func(t assert.TestingT, err error, msgAndArgs ...any) bool {
		return assert.ErrorIs(t, err, target, msgAndArgs...)
	}
}
