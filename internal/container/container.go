// Package container assembles the service dependencies.
package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"google.golang.org/grpc"
	grpchealth "google.golang.org/grpc/health"

	"github.com/ArtemST2006/AvitoLab/internal/config"
	"github.com/ArtemST2006/AvitoLab/internal/consumer/tripcommands"
	"github.com/ArtemST2006/AvitoLab/internal/gateway/push"
	grpctrip "github.com/ArtemST2006/AvitoLab/internal/grpc/trip"
	grpcaddposition "github.com/ArtemST2006/AvitoLab/internal/grpc/trip/addposition"
	grpccreate "github.com/ArtemST2006/AvitoLab/internal/grpc/trip/create"
	grpcfinish "github.com/ArtemST2006/AvitoLab/internal/grpc/trip/finish"
	grpcget "github.com/ArtemST2006/AvitoLab/internal/grpc/trip/get"
	grpclistpositions "github.com/ArtemST2006/AvitoLab/internal/grpc/trip/listpositions"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/watchpositions"
	"github.com/ArtemST2006/AvitoLab/internal/http/health"
	httplistposition "github.com/ArtemST2006/AvitoLab/internal/http/position/list"
	httpsaveposition "github.com/ArtemST2006/AvitoLab/internal/http/position/save"
	"github.com/ArtemST2006/AvitoLab/internal/http/ready"
	"github.com/ArtemST2006/AvitoLab/internal/http/router"
	httpcreate "github.com/ArtemST2006/AvitoLab/internal/http/trip/create"
	httpfinish "github.com/ArtemST2006/AvitoLab/internal/http/trip/finish"
	httpget "github.com/ArtemST2006/AvitoLab/internal/http/trip/get"
	"github.com/ArtemST2006/AvitoLab/internal/infra/kafka"
	"github.com/ArtemST2006/AvitoLab/internal/infra/positionstream"
	"github.com/ArtemST2006/AvitoLab/internal/infra/postgres"
	"github.com/ArtemST2006/AvitoLab/internal/infra/postgres/transaction"
	"github.com/ArtemST2006/AvitoLab/internal/infra/telemetry"
	positionrepo "github.com/ArtemST2006/AvitoLab/internal/repository/position"
	triprepo "github.com/ArtemST2006/AvitoLab/internal/repository/trip"
	uselistposition "github.com/ArtemST2006/AvitoLab/internal/usecase/position/list"
	usesaveposition "github.com/ArtemST2006/AvitoLab/internal/usecase/position/save"
	usecreate "github.com/ArtemST2006/AvitoLab/internal/usecase/trip/create"
	usefinish "github.com/ArtemST2006/AvitoLab/internal/usecase/trip/finish"
	useget "github.com/ArtemST2006/AvitoLab/internal/usecase/trip/get"
	positionworker "github.com/ArtemST2006/AvitoLab/internal/worker/positions"
)

// App owns the service servers and resources.
type App struct {
	Server *http.Server
	Log    *slog.Logger
	close  func(context.Context) error

	GRPCServer          *grpc.Server
	GRPCHealth          *grpchealth.Server
	stopPositionStreams func()
}

// New is the composition root for concrete dependencies.
func New(ctx context.Context, cfg *config.Config) (*App, error) {
	log, shutdown, err := telemetry.Setup(ctx, "trip-service", cfg.LogLevel, cfg.Env)
	if err != nil {
		return nil, fmt.Errorf("initialize OpenTelemetry: %w", err)
	}

	cleanupTelemetry := func() {
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		if shutdownErr := shutdown(shutdownCtx); shutdownErr != nil {
			log.Error("OpenTelemetry shutdown failed", slog.Any("error", shutdownErr))
		}
	}

	grpcInterceptors, err := grpctrip.ServerInterceptors(log)
	if err != nil {
		cleanupTelemetry()
		return nil, fmt.Errorf("initialize gRPC interceptors: %w", err)
	}

	pool, err := postgres.NewPool(ctx, cfg.Database)
	if err != nil {
		cleanupTelemetry()
		return nil, fmt.Errorf("initialize PostgreSQL: %w", err)
	}

	repo := triprepo.New(pool)
	positions := positionrepo.New(pool)
	tx := transaction.New(pool)

	tripMetrics, err := telemetry.NewTripMetrics()
	if err != nil {
		pool.Close()
		cleanupTelemetry()
		return nil, fmt.Errorf("initialize trip metrics: %w", err)
	}

	activeTrips, err := telemetry.RegisterActiveTrips(repo, cfg.Database.QueryTimeout)
	if err != nil {
		pool.Close()
		cleanupTelemetry()
		return nil, fmt.Errorf("initialize active trips gauge: %w", err)
	}

	positionQueue := positionworker.NewQueue(cfg.PositionQueueSize)
	pushGateway, err := push.New(cfg.PushGRPCAddress, cfg.PushRequestTimeout)
	if err != nil {
		_ = activeTrips.Unregister()
		pool.Close()
		cleanupTelemetry()
		return nil, fmt.Errorf("initialize push gateway: %w", err)
	}

	staleMetrics, err := telemetry.NewStaleCheckMetrics()
	if err != nil {
		pushGateway.Close()
		_ = activeTrips.Unregister()
		pool.Close()
		cleanupTelemetry()
		return nil, fmt.Errorf("initialize stale check metrics: %w", err)
	}
	positionMetrics, err := telemetry.NewPositionMetrics()
	if err != nil {
		pushGateway.Close()
		_ = activeTrips.Unregister()
		pool.Close()
		cleanupTelemetry()
		return nil, fmt.Errorf("initialize position metrics: %w", err)
	}

	positionPool := positionworker.NewPool(
		positionQueue, pushGateway, positionMetrics, log,
		cfg.PositionWorkers, cfg.PushRequestTimeout,
	)
	positionGauges, err := telemetry.RegisterPositionPoolGauges(positionQueue, positionPool)
	if err != nil {
		pushGateway.Close()
		_ = activeTrips.Unregister()
		pool.Close()
		cleanupTelemetry()
		return nil, fmt.Errorf("initialize position pool gauges: %w", err)
	}
	scanner := positionworker.NewScanner(
		repo, positionQueue, staleMetrics, positionMetrics, log,
		cfg.PositionCheckInterval,
		cfg.PositionStaleAfter,
		cfg.Database.QueryTimeout,
	)

	eventProducer, err := kafka.NewProducer(
		cfg.Broker.Brokers,
		cfg.Broker.EventsTopic,
		cfg.Broker.PublishTimeout,
	)
	if err != nil {
		_ = positionGauges.Unregister()
		_ = activeTrips.Unregister()
		pushGateway.Close()
		pool.Close()
		cleanupTelemetry()
		return nil, fmt.Errorf("initialize trip events producer: %w", err)
	}

	cleanupBrokerStartup := func() {
		eventProducer.Close()
		_ = positionGauges.Unregister()
		_ = activeTrips.Unregister()
		pushGateway.Close()
		pool.Close()
		cleanupTelemetry()
	}

	createUC := usecreate.New(repo, repo, tx, tripMetrics)
	commandHandler := tripcommands.New(createUC, cfg.Database.QueryTimeout)
	handleRecord, err := commandHandler.WithDLQ(eventProducer, cfg.Broker.CommandsDLQTopic, log)
	if err != nil {
		cleanupBrokerStartup()
		return nil, fmt.Errorf("initialize trip commands handler: %w", err)
	}

	positionHub := positionstream.New()
	finishUC := usefinish.WithEventPublishing(usefinish.New(repo, tx, tripMetrics).
		WithCompletionCallback(positionHub.CloseTrip),
		eventProducer, log)
	savePositionUC := usesaveposition.New(positions, repo, tx).
		WithPublisher(positionHub.Publish)
	getUC := useget.New(repo)
	listPositionsUC := uselistposition.New(repo, positions)

	handler, err := router.New(log, &router.Server{
		Create:        httpcreate.New(createUC, log, cfg.Database.QueryTimeout),
		Get:           httpget.New(getUC, log, cfg.Database.QueryTimeout),
		Finish:        httpfinish.New(finishUC, log, cfg.Database.QueryTimeout),
		HealthCheck:   health.New(),
		ReadyCheck:    ready.New(pool, log, cfg.Database.QueryTimeout),
		SavePosition:  httpsaveposition.New(savePositionUC, positionQueue, positionMetrics, log, cfg.Database.QueryTimeout),
		ListPositions: httplistposition.New(listPositionsUC, log, cfg.Database.QueryTimeout),
	})
	if err != nil {
		cleanupBrokerStartup()
		return nil, fmt.Errorf("initialize HTTP router: %w", err)
	}

	queryTimeout := cfg.Database.QueryTimeout
	grpcServer, grpcHealth := grpctrip.NewServer(grpctrip.Handlers{
		Create:         grpccreate.New(createUC, log, queryTimeout),
		Get:            grpcget.New(getUC, log, queryTimeout),
		Finish:         grpcfinish.New(finishUC, log, queryTimeout),
		AddPosition:    grpcaddposition.New(savePositionUC, positionQueue, positionMetrics, log, queryTimeout),
		ListPositions:  grpclistpositions.New(listPositionsUC, log, queryTimeout),
		WatchPositions: watchpositions.New(getUC, positionHub, log, queryTimeout),
	}, grpcInterceptors...)

	appCtx := context.WithoutCancel(ctx)
	workerCtx, cancelWorkers := context.WithCancel(appCtx)
	scannerCtx, cancelScanner := context.WithCancel(appCtx)
	scannerDone := make(chan struct{})

	pollCtx, stopPolling := context.WithCancel(ctx)
	consumerCtx, cancelConsumer := context.WithCancel(appCtx)
	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		kafka.RunConsumer(pollCtx, consumerCtx, cfg.Broker, handleRecord, log)
	}()

	positionPool.Start(workerCtx)
	go func() {
		defer close(scannerDone)
		scanner.Run(scannerCtx)
	}()

	return &App{
		Server: &http.Server{
			Addr: cfg.HTTPServer.Address, Handler: handler,
			ReadHeaderTimeout: cfg.HTTPServer.ReadHeaderTimeout,
			ReadTimeout:       cfg.HTTPServer.ReadTimeout,
			WriteTimeout:      cfg.HTTPServer.WriteTimeout,
			IdleTimeout:       cfg.HTTPServer.IdleTimeout,
		},
		GRPCServer:          grpcServer,
		GRPCHealth:          grpcHealth,
		stopPositionStreams: positionHub.Close,
		Log:                 log,
		close: func(ctx context.Context) error {
			stopPolling()
			cancelScanner()

			var consumerErr, scannerErr error
			select {
			case <-consumerDone:
			case <-ctx.Done():
				consumerErr = fmt.Errorf("stop trip commands consumer: %w", ctx.Err())
			}
			cancelConsumer()
			select {
			case <-scannerDone:
			case <-ctx.Done():
				scannerErr = fmt.Errorf("stop position scanner: %w", ctx.Err())
			}

			positionQueue.Close()
			workerErr := positionPool.Wait(ctx)
			cancelWorkers()

			closed := make(chan error, 2)
			go func() {
				pushGateway.Close()
				eventProducer.Close()
				closed <- nil
			}()
			go func() {
				unregisterErr := errors.Join(positionGauges.Unregister(), activeTrips.Unregister())
				telemetryErr := shutdown(ctx)
				pool.Close()
				closed <- errors.Join(unregisterErr, telemetryErr)
			}()

			closeErr := errors.Join(consumerErr, scannerErr, workerErr)
			for range cap(closed) {
				select {
				case err := <-closed:
					closeErr = errors.Join(closeErr, err)
				case <-ctx.Done():
					return errors.Join(closeErr, fmt.Errorf("close service resources: %w", ctx.Err()))
				}
			}
			return closeErr
		},
	}, nil
}
