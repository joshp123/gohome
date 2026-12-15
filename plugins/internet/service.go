package internet

import (
	"context"

	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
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
	if s.prober == nil {
		return nil, status.Error(codes.FailedPrecondition, "internet prober not configured")
	}
	snap := s.prober.Snapshot()
	out := &internetv1.InternetStatus{
		WanUp:      snap.WanUp,
		GatewayUp:  snap.GatewayUp,
		ObservedAt: timestamppb.New(snap.ObservedAt),
	}
	for _, t := range snap.Targets {
		out.IcmpTargets = append(out.IcmpTargets, &internetv1.IcmpTargetStatus{
			Name:                t.Name,
			Role:                t.Role,
			Reachable:           t.Reachable,
			LastRttMilliseconds: t.LastRTTMs,
			JitterMilliseconds:  t.JitterMs,
			ProbesSent:          t.ProbesSent,
			ProbesFailed:        t.ProbesFailed,
		})
	}
	if snap.DNS != nil {
		dnsProto := &internetv1.DnsProbeStatus{
			Resolver:           snap.DNS.Resolver,
			Ok:                 snap.DNS.OK,
			LookupMilliseconds: snap.DNS.LookupMs,
			ChecksTotal:        snap.DNS.ChecksTotal,
			FailuresTotal:      snap.DNS.FailuresTotal,
		}
		if !snap.DNS.ObservedAt.IsZero() {
			dnsProto.ObservedAt = timestamppb.New(snap.DNS.ObservedAt)
		}
		out.Dns = dnsProto
	}
	if snap.HTTPS != nil {
		httpsProto := &internetv1.HttpsProbeStatus{
			Target:            snap.HTTPS.Target,
			Ok:                snap.HTTPS.OK,
			TtfbMilliseconds:  snap.HTTPS.TTFBMs,
			TotalMilliseconds: snap.HTTPS.TotalMs,
			StatusCode:        snap.HTTPS.StatusCode,
			EdgeLocation:      snap.HTTPS.EdgeLocation,
			ChecksTotal:       snap.HTTPS.ChecksTotal,
			FailuresTotal:     snap.HTTPS.FailuresTotal,
		}
		if !snap.HTTPS.ObservedAt.IsZero() {
			httpsProto.ObservedAt = timestamppb.New(snap.HTTPS.ObservedAt)
		}
		out.Https = httpsProto
	}
	outages := &internetv1.OutageSummary{
		WanOutagesTotal:   snap.Outages.WanOutagesTotal,
		LanOutagesTotal:   snap.Outages.LanOutagesTotal,
		ActiveOutageScope: snap.ActiveOutageScope,
	}
	if !snap.ActiveOutageStart.IsZero() {
		outages.ActiveOutageStartedAt = timestamppb.New(snap.ActiveOutageStart)
	}
	for _, rec := range snap.Outages.RecentOutages {
		outages.RecentOutages = append(outages.RecentOutages, &internetv1.OutageRecord{
			Scope:           rec.Scope,
			StartedAt:       timestamppb.New(rec.StartedAt),
			EndedAt:         timestamppb.New(rec.EndedAt),
			DurationSeconds: rec.DurationSeconds,
		})
	}
	out.Outages = outages
	return &internetv1.GetInternetStatusResponse{Status: out}, nil
}
