package kafka

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const (
	maxPollRecords      = 100
	partitionBufferSize = 4
	offsetUnknown       = -1
)

type ConsumerConfig struct {
	Brokers        []string
	Topic          string
	Group          string
	RequestTimeout time.Duration
}

type Consumer struct {
	client  *kgo.Client
	handler handler
	log     logger
	tracer  trace.Tracer
	timeout time.Duration

	mu         sync.Mutex
	partitions map[int32]*partition
	base       context.Context
	cancel     context.CancelFunc
	done       chan struct{}
}

type partition struct {
	records       chan []*kgo.Record
	quit          chan struct{}
	done          chan struct{}
	highWatermark atomic.Int64
	next          atomic.Int64
}

func NewConsumer(cfg ConsumerConfig, h handler, tp trace.TracerProvider, mp metric.MeterProvider, log logger) (*Consumer, error) {
	c := &Consumer{
		handler:    h,
		log:        log,
		tracer:     tp.Tracer(instrumentationName),
		timeout:    cfg.RequestTimeout,
		partitions: map[int32]*partition{},
	}

	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ConsumerGroup(cfg.Group),
		kgo.ConsumeTopics(cfg.Topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.OnPartitionsAssigned(c.assigned),
		kgo.OnPartitionsRevoked(c.revoked),
		kgo.OnPartitionsLost(c.revoked),
	)
	if err != nil {
		return nil, fmt.Errorf("create kafka consumer: %w", err)
	}

	c.client = client

	_, err = mp.Meter(instrumentationName).Int64ObservableGauge("tripgo.consumer.lag",
		metric.WithUnit("{message}"),
		metric.WithDescription("Number of messages in assigned partitions that are not processed yet"),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			o.Observe(c.lag())
			return nil
		}),
	)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("create tripgo.consumer.lag: %w", err)
	}

	return c, nil
}

func (c *Consumer) Start(ctx context.Context) {
	c.mu.Lock()
	c.base = context.WithoutCancel(ctx)
	ctx, c.cancel = context.WithCancel(ctx)
	c.done = make(chan struct{})
	c.mu.Unlock()

	go c.poll(ctx)
}

func (c *Consumer) Stop(ctx context.Context) error {
	c.mu.Lock()
	cancel, done := c.cancel, c.done
	c.mu.Unlock()

	if cancel != nil {
		cancel()

		select {
		case <-done:
		case <-ctx.Done():
			return fmt.Errorf("kafka consumer did not stop polling in time: %w", ctx.Err())
		}
	}

	if err := c.stopPartitions(ctx, c.takeAll()); err != nil {
		return err
	}

	c.client.CloseAllowingRebalance()

	return nil
}

func (c *Consumer) poll(ctx context.Context) {
	defer close(c.done)

	for {
		fetches := c.client.PollRecords(ctx, maxPollRecords)
		if ctx.Err() != nil || fetches.IsClientClosed() {
			c.client.AllowRebalance()
			return
		}

		fetches.EachError(func(topic string, p int32, err error) {
			c.log.WarnContext(ctx, "kafka fetch failed",
				slog.String("topic", topic),
				slog.Int("partition", int(p)),
				slog.Any("error", err),
			)
		})

		fetches.EachPartition(func(p kgo.FetchTopicPartition) {
			c.dispatch(ctx, p)
		})

		c.client.AllowRebalance()
	}
}

func (c *Consumer) dispatch(ctx context.Context, p kgo.FetchTopicPartition) {
	if len(p.Records) == 0 {
		return
	}

	c.mu.Lock()
	pc := c.partitions[p.Partition]
	c.mu.Unlock()

	if pc == nil {
		return
	}

	pc.highWatermark.Store(p.HighWatermark)
	pc.next.CompareAndSwap(offsetUnknown, p.Records[0].Offset)

	select {
	case pc.records <- p.Records:
	case <-pc.done:
	case <-ctx.Done():
	}
}

func (c *Consumer) assigned(_ context.Context, _ *kgo.Client, assigned map[string][]int32) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, partitions := range assigned {
		for _, p := range partitions {
			pc := &partition{
				records: make(chan []*kgo.Record, partitionBufferSize),
				quit:    make(chan struct{}),
				done:    make(chan struct{}),
			}
			pc.next.Store(offsetUnknown)
			c.partitions[p] = pc

			go c.work(pc)
		}
	}
}

func (c *Consumer) revoked(ctx context.Context, _ *kgo.Client, revoked map[string][]int32) {
	c.mu.Lock()

	stopped := make([]*partition, 0, len(c.partitions))

	for _, partitions := range revoked {
		for _, p := range partitions {
			if pc, ok := c.partitions[p]; ok {
				stopped = append(stopped, pc)
				delete(c.partitions, p)
			}
		}
	}

	c.mu.Unlock()

	if err := c.stopPartitions(ctx, stopped); err != nil {
		c.log.ErrorContext(ctx, "kafka partitions were not released in time", slog.Any("error", err))
	}
}

func (c *Consumer) takeAll() []*partition {
	c.mu.Lock()
	defer c.mu.Unlock()

	all := make([]*partition, 0, len(c.partitions))
	for p, pc := range c.partitions {
		all = append(all, pc)
		delete(c.partitions, p)
	}

	return all
}

func (c *Consumer) stopPartitions(ctx context.Context, partitions []*partition) error {
	for _, pc := range partitions {
		close(pc.quit)
	}

	for _, pc := range partitions {
		select {
		case <-pc.done:
		case <-ctx.Done():
			return fmt.Errorf("kafka partition workers did not stop in time: %w", ctx.Err())
		}
	}

	return nil
}

func (c *Consumer) work(pc *partition) {
	defer close(pc.done)

	for {
		select {
		case <-pc.quit:
			return
		case records := <-pc.records:
			for _, r := range records {
				select {
				case <-pc.quit:
					return
				default:
				}

				if err := c.process(r); err != nil {
					c.log.ErrorContext(c.baseContext(), "kafka partition stopped: message is neither processed nor sent to DLQ",
						slog.String("topic", r.Topic),
						slog.Int("partition", int(r.Partition)),
						slog.Int64("offset", r.Offset),
						slog.Any("error", err),
					)

					return
				}

				pc.next.Store(r.Offset + 1)
			}
		}
	}
}

func (c *Consumer) process(r *kgo.Record) error {
	ctx, span := c.tracer.Start(c.baseContext(), "consume "+r.Topic,
		trace.WithNewRoot(),
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", r.Topic),
			attribute.Int("messaging.destination.partition.id", int(r.Partition)),
			attribute.Int64("messaging.kafka.offset", r.Offset),
		),
	)
	defer span.End()

	if err := c.handler.Handle(ctx, toMessage(r)); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "handle failed")

		return err
	}

	commitCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	if err := c.client.CommitRecords(commitCtx, r); err != nil {
		c.log.ErrorContext(ctx, "commit offset failed, message may be delivered again",
			slog.String("topic", r.Topic),
			slog.Int("partition", int(r.Partition)),
			slog.Int64("offset", r.Offset),
			slog.Any("error", err),
		)
	}

	return nil
}

func (c *Consumer) baseContext() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.base
}

func (c *Consumer) lag() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	var total int64

	for _, pc := range c.partitions {
		next := pc.next.Load()
		if next == offsetUnknown {
			continue
		}

		if lag := pc.highWatermark.Load() - next; lag > 0 {
			total += lag
		}
	}

	return total
}
