package retry_test

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"
)

func TestBackoff_Delay(t *testing.T) {
	tests := []struct {
		name   string
		jitter float64
		random float64
		want   []time.Duration
	}{
		{
			name: "без jitter задержка растёт по формуле и упирается в max",
			want: []time.Duration{
				100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond,
				800 * time.Millisecond, 1600 * time.Millisecond, 2 * time.Second, 2 * time.Second,
			},
		},
		{
			name:   "jitter уменьшает задержку на случайную долю",
			jitter: 0.2,
			random: 0.5,
			want:   []time.Duration{90 * time.Millisecond, 180 * time.Millisecond, 360 * time.Millisecond},
		},
		{
			name:   "нулевое случайное число даёт верхнюю границу коридора",
			jitter: 0.2,
			random: 0,
			want:   []time.Duration{100 * time.Millisecond, 200 * time.Millisecond},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := retry.NewBackoff(config(tt.jitter), func() float64 { return tt.random })

			for attempt, want := range tt.want {
				assert.Equal(t, want, b.Delay(attempt), "попытка %d", attempt)
			}
		})
	}
}

func TestBackoff_DelayStaysInJitterCorridor(t *testing.T) {
	b := retry.NewBackoff(config(0.2), rand.Float64)

	for attempt, upper := range []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond} {
		for range 1000 {
			delay := b.Delay(attempt)

			assert.LessOrEqual(t, delay, upper)
			assert.GreaterOrEqual(t, delay, upper*8/10)
		}
	}

	assert.LessOrEqual(t, b.Delay(10_000), 2*time.Second, "большой номер попытки не выходит за max")
}

func config(jitter float64) retry.BackoffConfig {
	return retry.BackoffConfig{Initial: 100 * time.Millisecond, Max: 2 * time.Second, Multiplier: 2, Jitter: jitter}
}
