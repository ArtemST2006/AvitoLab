package trip

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/addposition"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/create"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/finish"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/get"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/listpositions"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/watchpositions"
)

// Handlers are the transport entry points for Trip Service.
type Handlers struct {
	Create         *create.Handler
	Get            *get.Handler
	Finish         *finish.Handler
	AddPosition    *addposition.Handler
	ListPositions  *listpositions.Handler
	WatchPositions *watchpositions.Handler
}

type server struct {
	tripv1.UnimplementedTripServiceServer
	handlers Handlers
}

func (s *server) WatchTripPositions(req *tripv1.WatchTripPositionsRequest, stream tripv1.TripService_WatchTripPositionsServer) error {
	return s.handlers.WatchPositions.Handle(req, stream)
}

func (s *server) CreateTrip(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	return s.handlers.Create.Handle(ctx, req)
}

func (s *server) GetTrip(ctx context.Context, req *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	return s.handlers.Get.Handle(ctx, req)
}

func (s *server) FinishTrip(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	return s.handlers.Finish.Handle(ctx, req)
}

func (s *server) AddPosition(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	return s.handlers.AddPosition.Handle(ctx, req)
}

func (s *server) ListPositions(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	return s.handlers.ListPositions.Handle(ctx, req)
}

// NewServer registers the trip RPCs, health checks, and server reflection.
func NewServer(handlers Handlers, options ...grpc.ServerOption) (*grpc.Server, *health.Server) {
	grpcServer := grpc.NewServer(options...)
	tripv1.RegisterTripServiceServer(grpcServer, &server{handlers: handlers})

	healthServer := health.NewServer()
	healthServer.SetServingStatus(tripv1.TripService_ServiceDesc.ServiceName, healthv1.HealthCheckResponse_SERVING)

	healthv1.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer)

	return grpcServer, healthServer
}
