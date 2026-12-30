package trip_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"

	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip"
)

func TestServerRegistration(t *testing.T) {
	server, health := trip.NewServer(trip.Handlers{})
	t.Cleanup(server.GracefulStop)

	services := server.GetServiceInfo()
	serviceName := tripv1.TripService_ServiceDesc.ServiceName
	info, ok := services[serviceName]
	require.True(t, ok)

	methods := make([]string, 0, len(info.Methods))
	for _, method := range info.Methods {
		methods = append(methods, method.Name)
		if method.Name == "WatchTripPositions" {
			require.True(t, method.IsServerStream)
			require.False(t, method.IsClientStream)
		}
	}
	require.ElementsMatch(t, []string{
		"CreateTrip", "GetTrip", "FinishTrip", "AddPosition", "ListPositions", "WatchTripPositions",
	}, methods)
	require.Contains(t, services, healthv1.Health_ServiceDesc.ServiceName)
	require.Contains(t, services, "grpc.reflection.v1.ServerReflection")

	response, err := health.Check(t.Context(), &healthv1.HealthCheckRequest{Service: serviceName})
	require.NoError(t, err)
	require.Equal(t, healthv1.HealthCheckResponse_SERVING, response.GetStatus())
}
