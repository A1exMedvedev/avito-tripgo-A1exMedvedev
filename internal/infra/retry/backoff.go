package retry

import (
	"math"
	"time"
)

type BackoffConfig struct {
	Initial    time.Duration
	Max        time.Duration
	Multiplier float64
	Jitter     float64
}

type Backoff struct {
	cfg    BackoffConfig
	random func() float64
}

func NewBackoff(cfg BackoffConfig, random func() float64) *Backoff {
	return &Backoff{cfg: cfg, random: random}
}

func (b *Backoff) Delay(attempt int) time.Duration {
	delay := float64(b.cfg.Initial) * math.Pow(b.cfg.Multiplier, float64(attempt))
	delay = min(delay, float64(b.cfg.Max))

	return time.Duration(delay * (1 - b.cfg.Jitter*b.random()))
}
