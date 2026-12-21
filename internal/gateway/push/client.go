package push

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pushv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/push/v1"
)

var (
	ErrUnavailable      = errors.New("push service is unavailable")
	ErrDeadlineExceeded = errors.New("push service did not answer in time")
	ErrRateLimited      = errors.New("push service rate limit exceeded")
	ErrRejected         = errors.New("push service rejected the request")
	ErrCanceled         = errors.New("push request was canceled")
)

type Client struct {
	conn       *grpc.ClientConn
	push       pushv1.PushServiceClient
	timeout    time.Duration
	resilience Resilience
}

func New(
	addr string,
	timeout time.Duration,
	resilience Resilience,
	tp trace.TracerProvider,
	mp metric.MeterProvider,
	propagator propagation.TextMapPropagator,
) (*Client, error) {
	metrics, err := clientMetrics(mp)
	if err != nil {
		return nil, err
	}

	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler(
			otelgrpc.WithTracerProvider(tp),
			otelgrpc.WithMeterProvider(noop.NewMeterProvider()),
			otelgrpc.WithPropagators(propagator),
		)),
		grpc.WithChainUnaryInterceptor(metrics),
	)
	if err != nil {
		return nil, fmt.Errorf("create push service client: %w", err)
	}

	return &Client{conn: conn, push: pushv1.NewPushServiceClient(conn), timeout: timeout, resilience: resilience}, nil
}

func (c *Client) RequestPosition(ctx context.Context, driverID, tripID uuid.UUID) error {
	req := &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data:        map[string]string{"trip_id": tripID.String()},
	}

	err := c.resilience.Retrier.Do(ctx, decide, func(ctx context.Context) error {
		return c.attempt(ctx, func(ctx context.Context) error { return c.send(ctx, req) })
	})
	if err != nil {
		return fmt.Errorf("send push: %w", err)
	}

	return nil
}

func (c *Client) send(ctx context.Context, req *pushv1.SendPushRequest) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	var header, trailer metadata.MD

	_, err := c.push.SendPush(ctx, req, grpc.Header(&header), grpc.Trailer(&trailer))
	if err == nil {
		return nil
	}

	err = classify(err)
	if after := retryAfter(header, trailer); after > 0 && errors.Is(err, ErrRateLimited) {
		return &retryAfterError{error: err, after: after}
	}

	return err
}

func (c *Client) Close() error {
	return c.conn.Close()
}

func classify(err error) error {
	st, ok := status.FromError(err)
	if !ok {
		return err
	}

	switch st.Code() {
	case codes.Unavailable:
		return fmt.Errorf("%w: %s", ErrUnavailable, st.Message())
	case codes.DeadlineExceeded:
		return fmt.Errorf("%w: %s", ErrDeadlineExceeded, st.Message())
	case codes.ResourceExhausted:
		return fmt.Errorf("%w: %s", ErrRateLimited, st.Message())
	case codes.InvalidArgument:
		return fmt.Errorf("%w: %s", ErrRejected, st.Message())
	case codes.Canceled:
		return fmt.Errorf("%w: %s", ErrCanceled, st.Message())
	default:
		return err
	}
}
