package push_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/gateway/push"
	pushv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/push/v1"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/breaker"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/ratelimit"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/retry"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type pushServer struct {
	pushv1.UnimplementedPushServiceServer

	send func(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error)
}

func (s *pushServer) SendPush(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
	return s.send(ctx, req)
}

func TestClient_RequestPosition(t *testing.T) {
	driverID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	tripID := uuid.MustParse("00000000-0000-4000-8000-000000000002")

	tests := []struct {
		name    string
		send    func(t *testing.T) func(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error)
		wantErr assert.ErrorAssertionFunc
	}{
		{
			name: "успех, команда принята",
			send: func(t *testing.T) func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
				return func(_ context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
					assert.Equal(t, pushv1.PushKind_PUSH_KIND_REQUEST_POSITION, req.GetKind())
					assert.Equal(t, driverID.String(), req.GetRecipientId())
					assert.Equal(t, map[string]string{"trip_id": tripID.String()}, req.GetData())
					assert.NotEmpty(t, req.GetRequestId())

					return &pushv1.SendPushResponse{MessageId: "1"}, nil
				}
			},
			wantErr: assert.NoError,
		},
		{
			name:    "UNAVAILABLE",
			send:    reply(codes.Unavailable),
			wantErr: errorIs(push.ErrUnavailable),
		},
		{
			name:    "RESOURCE_EXHAUSTED",
			send:    reply(codes.ResourceExhausted),
			wantErr: errorIs(push.ErrRateLimited),
		},
		{
			name:    "DEADLINE_EXCEEDED от сервиса",
			send:    reply(codes.DeadlineExceeded),
			wantErr: errorIs(push.ErrDeadlineExceeded),
		},
		{
			name:    "INVALID_ARGUMENT — запрос отклонён",
			send:    reply(codes.InvalidArgument),
			wantErr: errorIs(push.ErrRejected),
		},
		{
			name: "сервис не ответил за таймаут",
			send: func(*testing.T) func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
				return func(ctx context.Context, _ *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
					<-ctx.Done()
					return nil, ctx.Err()
				}
			},
			wantErr: errorIs(push.ErrDeadlineExceeded),
		},
		{
			name:    "прочие коды не путаются с известными",
			send:    reply(codes.Internal),
			wantErr: notKnown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newClient(t, &pushServer{send: tt.send(t)}, passThrough(gomock.NewController(t)))

			err := client.RequestPosition(context.Background(), driverID, tripID)

			tt.wantErr(t, err)
		})
	}
}

func TestClient_RetriesWithSameRequestID(t *testing.T) {
	ctrl := gomock.NewController(t)
	limiter := NewMocklimiter(ctrl)
	resilience := passThrough(ctrl)
	resilience.Limiter = limiter

	limiter.EXPECT().Wait(gomock.Any()).Return(nil).Times(2)

	retrier := NewMockretrier(ctrl)
	retrier.EXPECT().Do(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ func(error) retry.Decision, fn func(context.Context) error) error {
			assert.ErrorIs(t, fn(ctx), push.ErrUnavailable)
			return fn(ctx)
		})
	resilience.Retrier = retrier

	var requestIDs []string

	client := newClient(t, &pushServer{send: func(_ context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
		requestIDs = append(requestIDs, req.GetRequestId())
		if len(requestIDs) == 1 {
			return nil, status.Error(codes.Unavailable, "stub")
		}

		return &pushv1.SendPushResponse{MessageId: "1"}, nil
	}}, resilience)

	require.NoError(t, client.RequestPosition(context.Background(), uuid.New(), uuid.New()))
	require.Len(t, requestIDs, 2)
	assert.Equal(t, requestIDs[0], requestIDs[1], "для Push Service повтор — тот же запрос")
}

func TestClient_ErrorPolicy(t *testing.T) {
	tests := []struct {
		name         string
		code         codes.Code
		retryAfter   string
		limiterErr   error
		wantDecision retry.Decision
		wantOutcome  breaker.Outcome
	}{
		{
			name:         "UNAVAILABLE ретраится, для брейкера это ошибка",
			code:         codes.Unavailable,
			wantDecision: retry.Decision{Retry: true},
			wantOutcome:  breaker.Failure,
		},
		{
			name:         "DEADLINE_EXCEEDED ретраится, для брейкера это ошибка",
			code:         codes.DeadlineExceeded,
			wantDecision: retry.Decision{Retry: true},
			wantOutcome:  breaker.Failure,
		},
		{
			name:         "RESOURCE_EXHAUSTED ретраится, сервис жив",
			code:         codes.ResourceExhausted,
			wantDecision: retry.Decision{Retry: true},
			wantOutcome:  breaker.Success,
		},
		{
			name:         "RESOURCE_EXHAUSTED с retry-after ждёт указанное время",
			code:         codes.ResourceExhausted,
			retryAfter:   "3",
			wantDecision: retry.Decision{Retry: true, After: 3 * time.Second},
			wantOutcome:  breaker.Success,
		},
		{
			name:         "неразборчивый retry-after не мешает своей задержке",
			code:         codes.ResourceExhausted,
			retryAfter:   "soon",
			wantDecision: retry.Decision{Retry: true},
			wantOutcome:  breaker.Success,
		},
		{
			name:        "INVALID_ARGUMENT не ретраится, сервис жив",
			code:        codes.InvalidArgument,
			wantOutcome: breaker.Success,
		},
		{
			name:        "INTERNAL не ретраится, для брейкера это ошибка",
			code:        codes.Internal,
			wantOutcome: breaker.Failure,
		},
		{
			name:        "отказ своего лимитера не ретраится и не влияет на брейкер",
			limiterErr:  ratelimit.ErrLimited,
			wantOutcome: breaker.Ignored,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			retrier, limiter, circuitBreaker := NewMockretrier(ctrl), NewMocklimiter(ctrl), NewMockcircuitBreaker(ctrl)

			retrier.EXPECT().Do(gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, decide func(error) retry.Decision, fn func(context.Context) error) error {
					err := fn(ctx)
					assert.Equal(t, tt.wantDecision, decide(err))

					return err
				})
			circuitBreaker.EXPECT().Do(gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, judge func(error) breaker.Outcome, fn func(context.Context) error) error {
					err := fn(ctx)
					assert.Equal(t, tt.wantOutcome, judge(err))

					return err
				})
			limiter.EXPECT().Wait(gomock.Any()).Return(tt.limiterErr)

			client := newClient(t, &pushServer{send: func(ctx context.Context, _ *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
				if tt.retryAfter != "" {
					assert.NoError(t, grpc.SetTrailer(ctx, metadata.Pairs("retry-after", tt.retryAfter)))
				}

				return nil, status.Error(tt.code, "stub")
			}}, push.Resilience{Retrier: retrier, Limiter: limiter, Breaker: circuitBreaker})

			assert.Error(t, client.RequestPosition(context.Background(), uuid.New(), uuid.New()))
		})
	}
}

func passThrough(ctrl *gomock.Controller) push.Resilience {
	retrier, limiter, circuitBreaker := NewMockretrier(ctrl), NewMocklimiter(ctrl), NewMockcircuitBreaker(ctrl)

	retrier.EXPECT().Do(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ func(error) retry.Decision, fn func(context.Context) error) error {
			return fn(ctx)
		}).
		AnyTimes()
	circuitBreaker.EXPECT().Do(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ func(error) breaker.Outcome, fn func(context.Context) error) error {
			return fn(ctx)
		}).
		AnyTimes()
	limiter.EXPECT().Wait(gomock.Any()).Return(nil).AnyTimes()

	return push.Resilience{Retrier: retrier, Limiter: limiter, Breaker: circuitBreaker}
}

func newClient(t *testing.T, srv pushv1.PushServiceServer, resilience push.Resilience) *push.Client {
	t.Helper()

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	server := grpc.NewServer()
	pushv1.RegisterPushServiceServer(server, srv)

	served := make(chan struct{})

	go func() {
		defer close(served)

		_ = server.Serve(lis)
	}()

	client, err := push.New(lis.Addr().String(), 200*time.Millisecond, resilience,
		tracenoop.NewTracerProvider(), metricnoop.NewMeterProvider(), propagation.TraceContext{})
	require.NoError(t, err)

	t.Cleanup(func() {
		assert.NoError(t, client.Close())
		server.Stop()
		<-served
	})

	return client
}

func reply(code codes.Code) func(*testing.T) func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
	return func(*testing.T) func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
		return func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
			return nil, status.Error(code, "stub")
		}
	}
}

func errorIs(target error) assert.ErrorAssertionFunc {
	return func(t assert.TestingT, err error, msgAndArgs ...any) bool {
		return assert.ErrorIs(t, err, target, msgAndArgs...)
	}
}

func notKnown(t assert.TestingT, err error, msgAndArgs ...any) bool {
	return assert.Error(t, err, msgAndArgs...) &&
		assert.NotErrorIs(t, err, push.ErrUnavailable, msgAndArgs...) &&
		assert.NotErrorIs(t, err, push.ErrDeadlineExceeded, msgAndArgs...) &&
		assert.NotErrorIs(t, err, push.ErrRateLimited, msgAndArgs...) &&
		assert.NotErrorIs(t, err, push.ErrRejected, msgAndArgs...)
}
