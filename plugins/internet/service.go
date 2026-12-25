package internet

import (
	"context"

	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
	"google.golang.org/grpc"
)

type grpcService struct {
	internetv1.UnimplementedInternetServiceServer
	prober *Prober
}

// RegisterInternetService binds InternetService to a gRPC server.
func RegisterInternetService(server *grpc.Server, prober *Prober) {
	internetv1.RegisterInternetServiceServer(server, &grpcService{prober: prober})
}

func (s *grpcService) GetInternetStatus(_ context.Context, _ *internetv1.GetInternetStatusRequest) (*internetv1.GetInternetStatusResponse, error) {
	status, _ := s.prober.Snapshot()
	return &internetv1.GetInternetStatusResponse{Status: status}, nil
}
