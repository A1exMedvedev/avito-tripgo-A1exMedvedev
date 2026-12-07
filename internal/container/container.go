package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/config"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/consumer/tripcommands"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/gateway/push"
	grpclist "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/position/list"
	grpcsave "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/position/save"
	grpcserver "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/server"
	grpccreate "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/trip/create"
	grpcfinish "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/trip/finish"
	grpcget "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/trip/get"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/http/health"
	httplist "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/http/position/list"
	httpsave "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/http/position/save"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/http/router"
	httpcreate "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/http/trip/create"
	httpfinish "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/http/trip/finish"
	httpget "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/http/trip/get"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/clock"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/kafka"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/postgres"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/postgres/transaction"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/infra/telemetry"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/producer/tripevents"
	positionrepo "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/repository/position"
	triprepo "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/repository/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/service/idempotency"
	usecaselist "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/usecase/position/list"
	usecasesave "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/usecase/position/save"
	usecasecreate "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/usecase/trip/create"
	usecasefinish "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/usecase/trip/finish"
	usecaseget "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/usecase/trip/get"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/worker/positions"
)

type Container struct {
	log        *slog.Logger
	telemetry  *telemetry.Telemetry
	pool       *pgxpool.Pool
	push       *push.Client
	producer   *kafka.Producer
	consumer   *kafka.Consumer
	positions  *positions.Pool
	server     *http.Server
	grpcServer *grpc.Server
	grpcAddr   string
}

func New(ctx context.Context, cfg config.Config) (c *Container, err error) {
	log := telemetry.NewLogger(os.Stdout, cfg.LogLevel, cfg.Telemetry.ServiceName)

	tel, err := telemetry.New(ctx, cfg.Telemetry, log)
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			err = errors.Join(err, tel.Shutdown(context.WithoutCancel(ctx)))
		}
	}()

	pool, err := postgres.NewPool(ctx, cfg.DB, tel.TracerProvider, tel.MeterProvider)
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			pool.Close()
		}
	}()

	pushClient, err := push.New(cfg.Push.GRPCAddr, cfg.Push.RequestTimeout, tel.TracerProvider, tel.MeterProvider, tel.Propagator)
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			_ = pushClient.Close()
		}
	}()

	producer, err := kafka.NewProducer(cfg.Broker.Brokers, cfg.Broker.RequestTimeout, tel.TracerProvider, tel.MeterProvider)
	if err != nil {
		return nil, err
	}

	defer func() {
		if err != nil {
			producer.Close()
		}
	}()

	c = &Container{
		log:       log,
		telemetry: tel,
		pool:      pool,
		push:      pushClient,
		producer:  producer,
		grpcAddr:  cfg.GRPC.Addr,
	}

	handler, err := c.wire(cfg)
	if err != nil {
		return nil, err
	}

	c.server = &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           handler,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError),
	}

	return c, nil
}

func (c *Container) wire(cfg config.Config) (http.Handler, error) {
	txManager := transaction.NewManager(c.pool, pgx.ReadCommitted, cfg.DB.QueryTimeout)
	trips := triprepo.New(txManager, cfg.DB.QueryTimeout)
	tripPositions := positionrepo.New(txManager, cfg.DB.QueryTimeout)

	metrics, err := telemetry.NewTripMetrics(c.telemetry.MeterProvider)
	if err != nil {
		return nil, err
	}

	if err := telemetry.RegisterActiveTrips(c.telemetry.MeterProvider, trips.CountActive, c.log); err != nil {
		return nil, err
	}

	c.positions, err = positions.New(
		positions.Config{
			CheckInterval: cfg.Positions.CheckInterval,
			StaleAfter:    cfg.Positions.StaleAfter,
			Workers:       cfg.Positions.Workers,
			QueueSize:     cfg.Positions.QueueSize,
			PushTimeout:   cfg.Push.RequestTimeout,
		},
		trips,
		c.push,
		clock.Real{},
		c.telemetry.TracerProvider,
		c.telemetry.MeterProvider,
		c.log,
	)
	if err != nil {
		return nil, err
	}

	log := c.log
	events := tripevents.New(c.producer, cfg.Broker.EventsTopic, metrics, uuid.NewV7, now)

	createTrip := usecasecreate.New(trips, idempotency.New(trips, cfg.IdempotencyKeyTTL), txManager, metrics, log, now, uuid.NewV7)
	getTrip := usecaseget.New(trips)
	finishTrip := usecasefinish.New(trips, txManager, metrics, events, log, now)
	savePosition := usecasesave.New(trips, tripPositions, txManager, c.positions, metrics, now)
	listPositions := usecaselist.New(trips, tripPositions)

	c.consumer, err = kafka.NewConsumer(
		kafka.ConsumerConfig{
			Brokers:        cfg.Broker.Brokers,
			Topic:          cfg.Broker.CommandsTopic,
			Group:          cfg.Broker.ConsumerGroup,
			RequestTimeout: cfg.Broker.RequestTimeout,
		},
		tripcommands.New(createTrip, c.producer, cfg.Broker.CommandsDLQTopic, metrics, log, now),
		c.telemetry.TracerProvider,
		c.telemetry.MeterProvider,
		log,
	)
	if err != nil {
		return nil, err
	}

	c.grpcServer, err = grpcserver.New(
		grpcserver.Handlers{
			Create:        grpccreate.New(createTrip, log),
			Get:           grpcget.New(getTrip, log),
			Finish:        grpcfinish.New(finishTrip, log),
			SavePosition:  grpcsave.New(savePosition, log),
			ListPositions: grpclist.New(listPositions, log),
		},
		grpcserver.Telemetry{
			Log:            log,
			TracerProvider: c.telemetry.TracerProvider,
			MeterProvider:  c.telemetry.MeterProvider,
			Propagator:     c.telemetry.Propagator,
		},
	)
	if err != nil {
		return nil, err
	}

	return router.New(
		router.Handlers{
			Create:        httpcreate.New(createTrip, log),
			Get:           httpget.New(getTrip, log),
			Finish:        httpfinish.New(finishTrip, log),
			Health:        health.New(c.pool, cfg.DB.QueryTimeout, log),
			SavePosition:  httpsave.New(savePosition, log),
			ListPositions: httplist.New(listPositions, log),
		},
		router.Telemetry{
			Log:            log,
			TracerProvider: c.telemetry.TracerProvider,
			MeterProvider:  c.telemetry.MeterProvider,
			Propagator:     c.telemetry.Propagator,
		},
	)
}

func (c *Container) Logger() *slog.Logger {
	return c.log
}

func (c *Container) Start(ctx context.Context) <-chan error {
	failed := make(chan error, 2)

	c.positions.Start(ctx)
	c.consumer.Start(ctx)

	go func() {
		c.log.InfoContext(ctx, "http server started", slog.String("addr", c.server.Addr))

		if err := c.server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			failed <- fmt.Errorf("http server: %w", err)
		}
	}()

	go func() {
		if err := c.serveGRPC(ctx); err != nil {
			failed <- err
		}
	}()

	return failed
}

func (c *Container) serveGRPC(ctx context.Context) error {
	lis, err := (&net.ListenConfig{}).Listen(ctx, "tcp", c.grpcAddr)
	if err != nil {
		return fmt.Errorf("grpc server: %w", err)
	}

	c.log.InfoContext(ctx, "grpc server started", slog.String("addr", c.grpcAddr))

	if err := c.grpcServer.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return fmt.Errorf("grpc server: %w", err)
	}

	return nil
}

func (c *Container) Shutdown(ctx context.Context) {
	var wg sync.WaitGroup

	wg.Go(func() { c.shutdownHTTP(ctx) })
	wg.Go(func() { c.shutdownGRPC(ctx) })
	wg.Wait()

	if err := c.consumer.Stop(ctx); err != nil {
		c.log.ErrorContext(ctx, "kafka consumer stopped forcibly", slog.Any("error", err))
	}

	c.positions.StopScanner(ctx)

	if err := c.positions.StopWorkers(ctx); err != nil {
		c.log.ErrorContext(ctx, "position workers stopped forcibly", slog.Any("error", err))
	}

	c.producer.Close()

	if err := c.push.Close(); err != nil {
		c.log.WarnContext(ctx, "push client close failed", slog.Any("error", err))
	}

	if err := c.telemetry.Shutdown(ctx); err != nil {
		c.log.WarnContext(ctx, "telemetry shutdown failed", slog.Any("error", err))
	}

	c.pool.Close()
}

func (c *Container) shutdownHTTP(ctx context.Context) {
	if err := c.server.Shutdown(ctx); err != nil {
		c.log.ErrorContext(ctx, "graceful shutdown timed out, closing connections forcibly", slog.Any("error", err))

		_ = c.server.Close()
	}
}

func (c *Container) shutdownGRPC(ctx context.Context) {
	stopped := make(chan struct{})

	go func() {
		c.grpcServer.GracefulStop()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-ctx.Done():
		c.log.ErrorContext(ctx, "grpc graceful stop timed out, closing connections forcibly", slog.Any("error", ctx.Err()))
		c.grpcServer.Stop()
		<-stopped
	}
}

func now() time.Time {
	return time.Now().UTC().Truncate(time.Microsecond)
}
