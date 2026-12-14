package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const (
	maxPollRecords = 100
	pauseAt        = 100
	resumeAt       = 50
	retryDelay     = time.Second
	maxRetryDelay  = 30 * time.Second
)

type ConsumerConfig struct {
	Brokers        []string
	Topic          string
	Group          string
	RequestTimeout time.Duration
}

type Consumer struct {
	client  *kgo.Client
	admin   *kadm.Client
	topic   string
	group   string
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
	id   int32
	wake chan struct{}
	quit chan struct{}
	done chan struct{}

	mu      sync.Mutex
	pending []*kgo.Record
	paused  bool
}

func NewConsumer(cfg ConsumerConfig, h handler, tp trace.TracerProvider, mp metric.MeterProvider, log logger) (*Consumer, error) {
	c := &Consumer{
		topic:      cfg.Topic,
		group:      cfg.Group,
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
	c.admin = kadm.NewClient(client)

	_, err = mp.Meter(instrumentationName).Int64ObservableGauge("tripgo.consumer.lag",
		metric.WithUnit("{message}"),
		metric.WithDescription("Number of messages in the topic that are not committed by the consumer group"),
		metric.WithInt64Callback(c.observeLag),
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

		fetches.EachPartition(c.dispatch)

		c.client.AllowRebalance()
	}
}

func (c *Consumer) dispatch(p kgo.FetchTopicPartition) {
	if len(p.Records) == 0 {
		return
	}

	c.mu.Lock()
	pc := c.partitions[p.Partition]
	c.mu.Unlock()

	if pc == nil {
		return
	}

	pc.mu.Lock()
	pc.pending = append(pc.pending, p.Records...)

	if !pc.paused && len(pc.pending) >= pauseAt {
		pc.paused = true
		c.client.PauseFetchPartitions(map[string][]int32{c.topic: {pc.id}})
	}
	pc.mu.Unlock()

	select {
	case pc.wake <- struct{}{}:
	default:
	}
}

func (c *Consumer) assigned(_ context.Context, _ *kgo.Client, assigned map[string][]int32) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, partitions := range assigned {
		for _, p := range partitions {
			pc := &partition{
				id:   p,
				wake: make(chan struct{}, 1),
				quit: make(chan struct{}),
				done: make(chan struct{}),
			}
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
	defer c.resume(pc)

	for {
		select {
		case <-pc.quit:
			return
		default:
		}

		r := pc.next()
		if r == nil {
			select {
			case <-pc.quit:
				return
			case <-pc.wake:
				continue
			}
		}

		if !c.processUntilDone(pc, r) {
			return
		}

		if pc.pop() {
			c.resume(pc)
		}
	}
}

func (c *Consumer) processUntilDone(pc *partition, r *kgo.Record) bool {
	delay := retryDelay

	for {
		err := c.process(r)
		if err == nil {
			return true
		}

		c.log.ErrorContext(c.baseContext(), "message is neither processed nor sent to DLQ, partition is waiting for retry",
			slog.String("topic", r.Topic),
			slog.Int("partition", int(r.Partition)),
			slog.Int64("offset", r.Offset),
			slog.Duration("retry_in", delay),
			slog.Any("error", err),
		)

		select {
		case <-pc.quit:
			return false
		case <-time.After(delay):
		}

		delay = min(delay*2, maxRetryDelay)
	}
}

func (c *Consumer) resume(pc *partition) {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	if pc.paused {
		pc.paused = false
		c.client.ResumeFetchPartitions(map[string][]int32{c.topic: {pc.id}})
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

func (c *Consumer) observeLag(ctx context.Context, o metric.Int64Observer) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	lags, err := c.admin.Lag(ctx, c.group)
	if err == nil {
		err = lags.Error()
	}

	if errors.Is(err, kgo.ErrClientClosed) {
		return nil
	}

	if err != nil {
		c.log.WarnContext(ctx, "kafka consumer group lag is not available", slog.Any("error", err))
		return nil
	}

	o.Observe(lags[c.group].Lag.TotalByTopic()[c.topic].Lag)

	return nil
}

func (pc *partition) next() *kgo.Record {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	if len(pc.pending) == 0 {
		return nil
	}

	return pc.pending[0]
}

func (pc *partition) pop() bool {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	pc.pending[0] = nil
	pc.pending = pc.pending[1:]

	return pc.paused && len(pc.pending) <= resumeAt
}
