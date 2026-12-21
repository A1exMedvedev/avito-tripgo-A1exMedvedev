package breaker_test

import (
	"context"
	"errors"
	"sync"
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

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/breaker"
)

const openTimeout = 10 * time.Second

const (
	closed   = "closed"
	open     = "open"
	halfOpen = "half-open"
)

var (
	errFailure = errors.New("failure")
	errIgnored = errors.New("ignored")
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type step struct {
	wait    time.Duration
	result  error
	wantErr error
}

func TestBreaker_Do(t *testing.T) {
	opened := []step{
		{result: errFailure, wantErr: errFailure},
		{result: errFailure, wantErr: errFailure},
		{result: errFailure, wantErr: errFailure},
	}

	tests := []struct {
		name            string
		steps           []step
		wantCalls       int
		wantTransitions map[string]int64
	}{
		{
			name:            "полный цикл closed → open → half-open → closed",
			steps:           append(opened[:3:3], step{wantErr: breaker.ErrOpen}, step{wait: openTimeout}, step{}, step{}),
			wantCalls:       6,
			wantTransitions: map[string]int64{open: 1, halfOpen: 1, closed: 1},
		},
		{
			name:            "неудачная проба возвращает в open, пауза отсчитывается заново",
			steps:           append(opened[:3:3], step{wait: openTimeout, result: errFailure, wantErr: errFailure}, step{wait: openTimeout - 1, wantErr: breaker.ErrOpen}),
			wantCalls:       4,
			wantTransitions: map[string]int64{open: 2, halfOpen: 1},
		},
		{
			name: "успех сбрасывает счётчик ошибок",
			steps: []step{
				{result: errFailure, wantErr: errFailure},
				{result: errFailure, wantErr: errFailure},
				{},
				{result: errFailure, wantErr: errFailure},
				{result: errFailure, wantErr: errFailure},
				{},
			},
			wantCalls:       6,
			wantTransitions: map[string]int64{},
		},
		{
			name:            "проба без вердикта не меняет состояние и освобождает место для следующей",
			steps:           append(opened[:3:3], step{wait: openTimeout, result: errIgnored, wantErr: errIgnored}, step{}, step{}),
			wantCalls:       6,
			wantTransitions: map[string]int64{open: 1, halfOpen: 1, closed: 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, reader := newBreaker(t)
				calls := 0

				for i, s := range tt.steps {
					time.Sleep(s.wait)

					err := b.Do(t.Context(), judge, func(context.Context) error {
						calls++
						return s.result
					})
					require.ErrorIs(t, err, s.wantErr, "шаг %d", i)
				}

				assert.Equal(t, tt.wantCalls, calls)
				assert.Equal(t, tt.wantTransitions, transitions(t, reader))
			})
		})
	}
}

func TestBreaker_HalfOpenLetsThroughOnlyProbes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, _ := newBreaker(t)

		for range 3 {
			require.ErrorIs(t, b.Do(t.Context(), judge, func(context.Context) error { return errFailure }), errFailure)
		}

		time.Sleep(openTimeout)

		release := make(chan struct{})
		errs := make([]error, 10)

		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() {
				errs[i] = b.Do(t.Context(), judge, func(context.Context) error {
					<-release
					return nil
				})
			})
		}

		synctest.Wait()
		close(release)
		wg.Wait()

		rejected := 0

		for _, err := range errs {
			if errors.Is(err, breaker.ErrOpen) {
				rejected++
			}
		}

		assert.Equal(t, 8, rejected, "в сеть ушли только две пробы")
	})
}

func TestBreaker_LateResultOfPreviousStateIsIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, reader := newBreaker(t)
		release := make(chan struct{})

		var wg sync.WaitGroup
		wg.Go(func() {
			assert.ErrorIs(t, b.Do(t.Context(), judge, func(context.Context) error {
				<-release
				return errFailure
			}), errFailure)
		})
		synctest.Wait()

		for range 3 {
			require.ErrorIs(t, b.Do(t.Context(), judge, func(context.Context) error { return errFailure }), errFailure)
		}

		time.Sleep(openTimeout)
		require.NoError(t, b.Do(t.Context(), judge, func(context.Context) error { return nil }))

		close(release)
		wg.Wait()

		require.NoError(t, b.Do(t.Context(), judge, func(context.Context) error { return nil }))
		assert.Equal(t, map[string]int64{open: 1, halfOpen: 1, closed: 1}, transitions(t, reader))
	})
}

func newBreaker(t *testing.T) (*breaker.Breaker, *sdkmetric.ManualReader) {
	t.Helper()

	log := NewMocklogger(gomock.NewController(t))
	log.EXPECT().WarnContext(gomock.Any(), "circuit breaker changed state", gomock.Any()).AnyTimes()
	log.EXPECT().InfoContext(gomock.Any(), "circuit breaker changed state", gomock.Any()).AnyTimes()

	reader := sdkmetric.NewManualReader()

	b, err := breaker.New("push",
		breaker.Config{FailureThreshold: 3, SuccessThreshold: 2, OpenTimeout: openTimeout},
		sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), log)
	require.NoError(t, err)

	return b, reader
}

func judge(err error) breaker.Outcome {
	switch {
	case err == nil:
		return breaker.Success
	case errors.Is(err, errIgnored):
		return breaker.Ignored
	default:
		return breaker.Failure
	}
}

func transitions(t *testing.T, reader *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))

	result := map[string]int64{}

	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			require.True(t, ok)

			for _, point := range sum.DataPoints {
				value, _ := point.Attributes.Value(attribute.Key("state"))
				result[value.AsString()] = point.Value
			}
		}
	}

	return result
}
