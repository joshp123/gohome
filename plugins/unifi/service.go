package unifi

import (
	"context"

	unifiv1 "github.com/joshp123/gohome/proto/gen/plugins/unifi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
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
	if s.client == nil {
		return nil, status.Error(codes.FailedPrecondition, "unifi client not configured")
	}
	summary, err := s.client.FetchSiteSummary(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "fetch unifi site summary: %v", err)
	}
	out := &unifiv1.SiteSummary{
		ControllerName:    summary.ControllerName,
		HardwareShortname: summary.HardwareShortname,
		Site:              summary.Site,
		WiredClients:      summary.WiredClients,
		WirelessClients:   summary.WirelessClients,
		ObservedAt:        timestamppb.New(summary.ObservedAt),
	}
	for _, port := range summary.LanPorts {
		out.LanPorts = append(out.LanPorts, &unifiv1.SwitchPortTelemetry{
			DeviceName:             port.DeviceName,
			PortIndex:              port.PortIndex,
			Name:                   port.Name,
			InterfaceName:          port.InterfaceName,
			IsUplink:               port.IsUplink,
			Up:                     port.Up,
			SpeedMegabitsPerSecond: port.SpeedMegabitsPerSecond,
			FullDuplex:             port.FullDuplex,
			RxBytes:                port.RxBytes,
			TxBytes:                port.TxBytes,
			RxDropped:              port.RxDropped,
			TxDropped:              port.TxDropped,
			RxErrors:               port.RxErrors,
			TxErrors:               port.TxErrors,
		})
	}
	for _, sub := range summary.LanSubnets {
		out.LanSubnets = append(out.LanSubnets, &unifiv1.SubnetTelemetry{
			Name:             sub.Name,
			InterfaceName:    sub.InterfaceName,
			Up:               sub.Up,
			DhcpLeasesActive: sub.DHCPLeasesActive,
			DhcpLeasesMax:    sub.DHCPLeasesMax,
		})
	}
	for _, r := range summary.WifiRadios {
		out.WifiRadios = append(out.WifiRadios, &unifiv1.WifiRadioTelemetry{
			DeviceName:                            r.DeviceName,
			Band:                                  r.Band,
			Channel:                               r.Channel,
			ChannelWidthMegahertz:                 r.ChannelWidthMegahertz,
			TxPowerDbm:                            r.TxPowerDBM,
			ChannelUtilizationTotalPercent:        r.ChannelUtilizationTotalPercent,
			ChannelUtilizationSelfTxPercent:       r.ChannelUtilizationSelfTxPercent,
			ChannelUtilizationSelfRxPercent:       r.ChannelUtilizationSelfRxPercent,
			ChannelUtilizationInterferencePercent: r.ChannelUtilizationInterferencePercent,
			TxRetriesPercent:                      r.TxRetriesPercent,
			ActiveClients:                         r.ActiveClients,
		})
	}
	for _, vap := range summary.WifiVaps {
		out.WifiVaps = append(out.WifiVaps, &unifiv1.WifiVapTelemetry{
			DeviceName:          vap.DeviceName,
			Band:                vap.Band,
			Ssid:                vap.SSID,
			Up:                  vap.Up,
			RxBytes:             vap.RxBytes,
			TxBytes:             vap.TxBytes,
			TxAttempts:          vap.TxAttempts,
			TxRetries:           vap.TxRetries,
			TxDropped:           vap.TxDropped,
			RxDropped:           vap.RxDropped,
			ActiveClients:       vap.ActiveClients,
			AvgClientSignalDbm:  vap.AvgClientSignalDBM,
			SatisfactionPercent: vap.SatisfactionPercent,
		})
	}
	for _, agg := range summary.WifiBandSummaries {
		out.WifiBandSummaries = append(out.WifiBandSummaries, &unifiv1.WifiBandClientSummary{
			Band:              agg.Band,
			ActiveClients:     agg.ActiveClients,
			WeakSignalClients: agg.WeakSignalClients,
			MinSignalDbm:      agg.MinSignalDBM,
			Anomalies:         agg.Anomalies,
		})
	}
	if wan := summary.Wan; wan != nil {
		w := &unifiv1.WanTelemetry{
			DeviceName:                 wan.DeviceName,
			Up:                         wan.Up,
			LinkSpeedMegabitsPerSecond: wan.LinkSpeedMegabitsPerSecond,
			RxBytes:                    wan.RxBytes,
			TxBytes:                    wan.TxBytes,
			RxErrors:                   wan.RxErrors,
			TxErrors:                   wan.TxErrors,
			UptimeSeconds:              wan.UptimeSeconds,
			IspName:                    wan.ISPName,
			Asn:                        wan.ASN,
		}
		if st := wan.LatestSpeedtest; st != nil {
			w.LatestSpeedtest = speedtestToProto(*st)
		}
		out.Wan = w
	}
	for _, dev := range summary.Devices {
		nd := &unifiv1.NetworkDevice{
			Name:                dev.Name,
			Model:               dev.Model,
			DeviceType:          dev.DeviceType,
			Version:             dev.Version,
			Online:              dev.Online,
			UptimeSeconds:       dev.UptimeSeconds,
			CpuPercent:          dev.CPUPercent,
			MemoryPercent:       dev.MemoryPercent,
			LoadAverage_1M:      dev.LoadAverage1m,
			LoadAverage_5M:      dev.LoadAverage5m,
			LoadAverage_15M:     dev.LoadAverage15m,
			ActiveClients:       dev.ActiveClients,
			SatisfactionPercent: dev.SatisfactionPercent,
		}
		for _, temp := range dev.Temperatures {
			nd.Temperatures = append(nd.Temperatures, &unifiv1.DeviceTemperature{
				Sensor:  temp.Sensor,
				Celsius: temp.Celsius,
			})
		}
		out.Devices = append(out.Devices, nd)
	}
	return &unifiv1.GetSiteSummaryResponse{Summary: out}, nil
}

func (s *grpcService) GetSpeedtestHistory(ctx context.Context, _ *unifiv1.GetSpeedtestHistoryRequest) (*unifiv1.GetSpeedtestHistoryResponse, error) {
	if s.client == nil {
		return nil, status.Error(codes.FailedPrecondition, "unifi client not configured")
	}
	samples, err := s.client.FetchSpeedtestHistory(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "fetch unifi speedtest history: %v", err)
	}
	out := &unifiv1.GetSpeedtestHistoryResponse{
		Samples: make([]*unifiv1.WanSpeedtestSample, 0, len(samples)),
	}
	for _, sample := range samples {
		out.Samples = append(out.Samples, speedtestToProto(sample))
	}
	return out, nil
}

func speedtestToProto(sample WanSpeedtestSample) *unifiv1.WanSpeedtestSample {
	return &unifiv1.WanSpeedtestSample{
		RunAt:                    timestamppb.New(sample.RunAt),
		DownloadMegabitsPerSecond: sample.DownloadMegabitsPerSec,
		UploadMegabitsPerSecond:   sample.UploadMegabitsPerSec,
		LatencyMilliseconds:      sample.LatencyMilliseconds,
		ServerCity:               sample.ServerCity,
		ServerCountry:            sample.ServerCountry,
	}
}
