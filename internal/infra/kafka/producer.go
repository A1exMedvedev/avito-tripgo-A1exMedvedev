package kafka

import (
	"context"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

const instrumentationName = "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/kafka"

var durationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10}

type Producer struct {
	client   *kgo.Client
	timeout  time.Duration
	tracer   trace.Tracer
	duration metric.Float64Histogram
}

func NewProducer(brokers []string, timeout time.Duration, tp trace.TracerProvider, mp metric.MeterProvider) (*Producer, error) {
	duration, err := mp.Meter(instrumentationName).Float64Histogram("messaging.publish.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of publishing a message to the broker"),
		metric.WithExplicitBucketBoundaries(durationBuckets...),
	)
	if err != nil {
		return nil, fmt.Errorf("create messaging.publish.duration: %w", err)
	}

	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.RecordDeliveryTimeout(timeout),
		kgo.DisableIdempotentWrite(),
	)
	if err != nil {
		return nil, fmt.Errorf("create kafka producer: %w", err)
	}

	return &Producer{
		client:   client,
		timeout:  timeout,
		tracer:   tp.Tracer(instrumentationName),
		duration: duration,
	}, nil
}

func (p *Producer) Publish(ctx context.Context, m model.Message) error {
	destination := attribute.String("messaging.destination.name", m.Topic)

	ctx, span := p.tracer.Start(ctx, "publish "+m.Topic,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(attribute.String("messaging.system", "kafka"), destination),
	)
	defer span.End()

	ctx, cancel := context.WithTimeout(ctx, p.timeout)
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
