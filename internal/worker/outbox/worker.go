package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/worker/outbox"

type Config struct {
	PollInterval time.Duration
	BatchSize    int
}

type Worker struct {
	cfg     Config
	repo    repository
	tx      txManager
	events  publisher
	backoff backoff
	clock   clock
	now     func() time.Time
	tracer  trace.Tracer
	metrics *workerMetrics
	log     logger

	quit   chan struct{}
	done   chan struct{}
	cancel context.CancelFunc
}

type batchResult struct {
	published int
	failed    int
	err       error
}

func New(
	cfg Config,
	repo repository,
	tx txManager,
	events publisher,
	b backoff,
	clk clock,
	now func() time.Time,
	tp trace.TracerProvider,
	mp metric.MeterProvider,
	log logger,
) (*Worker, error) {
	m, err := newWorkerMetrics(mp, repo.CountPending, log)
	if err != nil {
		return nil, err
	}

	return &Worker{
		cfg:     cfg,
		repo:    repo,
		tx:      tx,
		events:  events,
		backoff: b,
		clock:   clk,
		now:     now,
		tracer:  tp.Tracer(tracerName),
		metrics: m,
		log:     log,
		quit:    make(chan struct{}),
		done:    make(chan struct{}),
	}, nil
}

func (w *Worker) Start(ctx context.Context) {
	ctx, w.cancel = context.WithCancel(context.WithoutCancel(ctx))

	go func() {
		defer close(w.done)
		w.run(ctx)
	}()

	w.log.InfoContext(ctx, "outbox publisher started",
		slog.Duration("poll_interval", w.cfg.PollInterval),
		slog.Int("batch_size", w.cfg.BatchSize),
	)
}

func (w *Worker) Stop(ctx context.Context) error {
	close(w.quit)

	select {
	case <-w.done:
		w.cancel()
		w.log.InfoContext(ctx, "outbox publisher stopped")

		return nil
	case <-ctx.Done():
		w.cancel()
		<-w.done

		return fmt.Errorf("outbox publisher did not finish the batch in time: %w", ctx.Err())
	}
}

func (w *Worker) run(ctx context.Context) {
	ticks, stop := w.clock.Tick(w.cfg.PollInterval)
	defer stop()

	for {
		select {
		case <-w.quit:
			return
		case <-ticks:
			w.drain(ctx)
		}
	}
}

func (w *Worker) drain(ctx context.Context) {
	for w.publishBatch(ctx) {
		select {
		case <-w.quit:
			return
		default:
		}
	}
}

func (w *Worker) publishBatch(ctx context.Context) (more bool) {
	ctx, span := w.tracer.Start(ctx, "outbox.publish", trace.WithNewRoot())
	defer span.End()

	w.observeAge(ctx)

	var res batchResult

	err := w.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		res, err = w.publishPending(ctx)

		return err
	})
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "publish outbox batch failed")
		w.log.WarnContext(ctx, "publish outbox batch failed", slog.Any("error", err))

		return false
	}

	span.SetAttributes(attribute.Int("outbox.published", res.published), attribute.Int("outbox.failed", res.failed))
	w.metrics.publishedEvents(ctx, resultOK, res.published)
	w.metrics.publishedEvents(ctx, resultError, res.failed)

	if res.failed > 0 {
		w.log.WarnContext(ctx, "outbox events were not published and are postponed",
			slog.Int("failed", res.failed),
			slog.Any("error", res.err),
		)
	}

	return res.failed == 0 && res.published == w.cfg.BatchSize
}

func (w *Worker) publishPending(ctx context.Context) (batchResult, error) {
	events, err := w.repo.LockPending(ctx, w.now(), w.cfg.BatchSize)
	if err != nil || len(events) == 0 {
		return batchResult{}, err
	}

	errs := w.events.Publish(ctx, events)
	now := w.now()
	published := make([]uuid.UUID, 0, len(events))

	for i, e := range events {
		if errs[i] == nil {
			published = append(published, e.ID)
			continue
		}

		if err := w.repo.MarkFailed(ctx, e.ID, errs[i].Error(), now.Add(w.backoff.Delay(e.Attempts))); err != nil {
			return batchResult{}, err
		}
	}

	if len(published) > 0 {
		if err := w.repo.MarkPublished(ctx, published, now); err != nil {
			return batchResult{}, err
		}
	}

	return batchResult{
		published: len(published),
		failed:    len(events) - len(published),
		err:       firstError(errs),
	}, nil
}

func (w *Worker) observeAge(ctx context.Context) {
	oldest, err := w.repo.OldestPending(ctx)
	if err != nil {
		w.log.WarnContext(ctx, "fetch oldest outbox event failed", slog.Any("error", err))
		return
	}

	if oldest != nil {
		w.metrics.oldestAge(ctx, w.now().Sub(*oldest))
	}
}

func firstError(errs []error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}

	return nil
}
