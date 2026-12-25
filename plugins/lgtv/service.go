package lgtv

import (
	"context"

	lgtvv1 "github.com/joshp123/gohome/proto/gen/plugins/lgtv/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type grpcService struct {
	lgtvv1.UnimplementedLgtvServiceServer
	client *Client
}

// RegisterLgtvService binds LgtvService to a gRPC server.
func RegisterLgtvService(server *grpc.Server, client *Client) {
	lgtvv1.RegisterLgtvServiceServer(server, &grpcService{client: client})
}

func (s *grpcService) GetTelevisionStatus(ctx context.Context, _ *lgtvv1.GetTelevisionStatusRequest) (*lgtvv1.GetTelevisionStatusResponse, error) {
	reading, err := s.client.FetchTelevisionStatus(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "fetch lgtv status: %v", err)
	}
	return &lgtvv1.GetTelevisionStatusResponse{Status: reading}, nil
}
