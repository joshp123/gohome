package unifi

import (
	"context"

	unifiv1 "github.com/joshp123/gohome/proto/gen/plugins/unifi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type grpcService struct {
	unifiv1.UnimplementedUniFiServiceServer
	client *Client
}

// RegisterUniFiService binds UniFiService to a gRPC server.
func RegisterUniFiService(server *grpc.Server, client *Client) {
	unifiv1.RegisterUniFiServiceServer(server, &grpcService{client: client})
}

func (s *grpcService) GetSiteSummary(ctx context.Context, _ *unifiv1.GetSiteSummaryRequest) (*unifiv1.GetSiteSummaryResponse, error) {
	summary, _, err := s.client.FetchSiteSummary(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "fetch unifi site summary: %v", err)
	}
	return &unifiv1.GetSiteSummaryResponse{Summary: summary}, nil
}

func (s *grpcService) GetSpeedtestHistory(ctx context.Context, _ *unifiv1.GetSpeedtestHistoryRequest) (*unifiv1.GetSpeedtestHistoryResponse, error) {
	samples, err := s.client.FetchSpeedtestHistory(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "fetch unifi speedtest history: %v", err)
	}
	return &unifiv1.GetSpeedtestHistoryResponse{Samples: samples}, nil
}
