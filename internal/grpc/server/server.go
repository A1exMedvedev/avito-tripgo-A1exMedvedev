package server

import (
	"context"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/interceptor"
)

type Handlers struct {
	Create        createHandler
	Get           getHandler
	Finish        finishHandler
	SavePosition  savePositionHandler
	ListPositions listPositionsHandler
}

type Telemetry struct {
	Log            logger
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider
	Propagator     propagation.TextMapPropagator
}

func New(h Handlers, tel Telemetry) (*grpc.Server, error) {
	metrics, err := interceptor.Metrics(tel.MeterProvider)
	if err != nil {
		return nil, err
	}

	srv := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler(
			otelgrpc.WithTracerProvider(tel.TracerProvider),
			otelgrpc.WithMeterProvider(noop.NewMeterProvider()),
			otelgrpc.WithPropagators(tel.Propagator),
		)),
		grpc.ChainUnaryInterceptor(
			interceptor.Logging(tel.Log),
			metrics,
			interceptor.Recover(tel.Log),
		),
	)

	tripv1.RegisterTripServiceServer(srv, &service{handlers: h})
	healthv1.RegisterHealthServer(srv, health.NewServer())
	reflection.Register(srv)

	return srv, nil
}

var _ tripv1.TripServiceServer = (*service)(nil)

type service struct {
	tripv1.UnimplementedTripServiceServer

	handlers Handlers
}

func (s *service) CreateTrip(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	return s.handlers.Create.Handle(ctx, req)
}

func (s *service) GetTrip(ctx context.Context, req *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	return s.handlers.Get.Handle(ctx, req)
}

func (s *service) FinishTrip(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	return s.handlers.Finish.Handle(ctx, req)
}

func (s *service) AddPosition(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	return s.handlers.SavePosition.Handle(ctx, req)
}

func (s *service) ListPositions(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	return s.handlers.ListPositions.Handle(ctx, req)
}
