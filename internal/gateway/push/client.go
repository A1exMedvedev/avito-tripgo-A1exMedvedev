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
	"google.golang.org/grpc/status"

	pushv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/push/v1"
)

var (
	ErrUnavailable      = errors.New("push service is unavailable")
	ErrDeadlineExceeded = errors.New("push service did not answer in time")
	ErrRateLimited      = errors.New("push service rate limit exceeded")
	ErrRejected         = errors.New("push service rejected the request")
)

type Client struct {
	conn    *grpc.ClientConn
	push    pushv1.PushServiceClient
	timeout time.Duration
}

func New(
	addr string,
	timeout time.Duration,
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

	return &Client{conn: conn, push: pushv1.NewPushServiceClient(conn), timeout: timeout}, nil
}

func (c *Client) RequestPosition(ctx context.Context, driverID, tripID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	_, err := c.push.SendPush(ctx, &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data:        map[string]string{"trip_id": tripID.String()},
	})
	if err != nil {
		return fmt.Errorf("send push: %w", classify(err))
	}

	return nil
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
	default:
		return err
	}
}
