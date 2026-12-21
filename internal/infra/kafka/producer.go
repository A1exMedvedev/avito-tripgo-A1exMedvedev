package kafka

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

const instrumentationName = "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/kafka"

var durationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10}

type ProducerConfig struct {
	Brokers        []string
	RequestTimeout time.Duration
	PublishTimeout time.Duration
}

type Producer struct {
	client   *kgo.Client
	cfg      ProducerConfig
	retrier  retrier
	tracer   trace.Tracer
	duration metric.Float64Histogram
}

func NewProducer(cfg ProducerConfig, r retrier, tp trace.TracerProvider, mp metric.MeterProvider) (*Producer, error) {
	duration, err := mp.Meter(instrumentationName).Float64Histogram("messaging.publish.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of publishing a message to the broker"),
		metric.WithExplicitBucketBoundaries(durationBuckets...),
	)
	if err != nil {
		return nil, fmt.Errorf("create messaging.publish.duration: %w", err)
	}

	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.RecordDeliveryTimeout(cfg.RequestTimeout),
		kgo.DisableIdempotentWrite(),
	)
	if err != nil {
		return nil, fmt.Errorf("create kafka producer: %w", err)
	}

	return &Producer{
		client:   client,
		cfg:      cfg,
		retrier:  r,
		tracer:   tp.Tracer(instrumentationName),
		duration: duration,
	}, nil
}

func (p *Producer) Publish(ctx context.Context, m model.Message) error {
	ctx, cancel := context.WithTimeout(ctx, p.cfg.PublishTimeout)
	defer cancel()

	return p.retrier.Do(ctx, decide, func(ctx context.Context) error { return p.publish(ctx, m) })
}

func (p *Producer) PublishBatch(ctx context.Context, messages []model.Message) []error {
	errs := make([]error, len(messages))

	var wg sync.WaitGroup
	for i, m := range messages {
		wg.Go(func() { errs[i] = p.publish(ctx, m) })
	}
	wg.Wait()

	return errs
}

func (p *Producer) publish(ctx context.Context, m model.Message) error {
	destination := attribute.String("messaging.destination.name", m.Topic)

	ctx, span := p.tracer.Start(ctx, "publish "+m.Topic,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(attribute.String("messaging.system", "kafka"), destination),
	)
	defer span.End()

	ctx, cancel := context.WithTimeout(ctx, p.cfg.RequestTimeout)
	defer cancel()

	started := time.Now()
	err := p.client.ProduceSync(ctx, toRecord(m)).FirstErr()
	p.duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(destination))

	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "publish failed")

		return fmt.Errorf("publish to %s: %w", m.Topic, err)
	}

	return nil
}

func (p *Producer) Close() {
	p.client.Close()
}

func toRecord(m model.Message) *kgo.Record {
	headers := make([]kgo.RecordHeader, 0, len(m.Headers))
	for _, h := range m.Headers {
		headers = append(headers, kgo.RecordHeader{Key: h.Key, Value: h.Value})
	}

	return &kgo.Record{Topic: m.Topic, Key: m.Key, Value: m.Value, Headers: headers}
}

func toMessage(r *kgo.Record) model.Message {
	headers := make([]model.Header, 0, len(r.Headers))
	for _, h := range r.Headers {
		headers = append(headers, model.Header{Key: h.Key, Value: h.Value})
	}

	return model.Message{
		Topic:     r.Topic,
		Partition: r.Partition,
		Offset:    r.Offset,
		Key:       r.Key,
		Value:     r.Value,
		Headers:   headers,
	}
}

func decide(err error) retry.Decision {
	return retry.Decision{Retry: errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, kgo.ErrRecordTimeout) ||
		kgo.IsRetryableBrokerErr(err) ||
		kerr.IsRetriable(err)}
}
