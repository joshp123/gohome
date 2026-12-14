package lgtv

import (
	"context"

	lgtvv1 "github.com/joshp123/gohome/proto/gen/plugins/lgtv/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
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
	if s.client == nil {
		return nil, status.Error(codes.FailedPrecondition, "lgtv client not configured")
	}
	reading, err := s.client.FetchTelevisionStatus(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "fetch lgtv status: %v", err)
	}
	return &lgtvv1.GetTelevisionStatusResponse{
		Status: toProtoTelevisionStatus(reading),
	}, nil
}

func toProtoTelevisionStatus(reading TelevisionStatus) *lgtvv1.TelevisionStatus {
	out := &lgtvv1.TelevisionStatus{
		DeviceName:      reading.DeviceName,
		Host:            reading.Host,
		Reachable:       reading.Reachable,
		PowerState:      toProtoPowerState(reading.PowerState),
		PowerStateRaw:   reading.PowerStateRaw,
		ModelName:       reading.ModelName,
		FirmwareVersion: reading.FirmwareVersion,
		SdkVersion:      reading.SDKVersion,
		ForegroundAppId: reading.ForegroundAppID,
		ObservedAt:      timestamppb.New(reading.ObservedAt),
	}

	if reading.Video != nil {
		out.Video = &lgtvv1.VideoOutputSignal{
			Connected:       reading.Video.Connected,
			Sink:            reading.Video.Sink,
			AppId:           reading.Video.AppID,
			Source:          reading.Video.Source,
			ContentType:     reading.Video.ContentType,
			Width:           reading.Video.Width,
			Height:          reading.Video.Height,
			FrameRateHz:     reading.Video.FrameRateHz,
			ScanType:        reading.Video.ScanType,
			Muted:           reading.Video.Muted,
			HdrType:         reading.Video.HDRType,
			GameMode:        reading.Video.GameMode,
			AllmEnabled:     reading.Video.ALLMEnabled,
			FreesyncEnabled: reading.Video.FreeSyncEnabled,
			HfrEnabled:      reading.Video.HFREnabled,
			DscEnabled:      reading.Video.DSCEnabled,
			PixelEncoding:   reading.Video.PixelEncoding,
			Colorimetry:     reading.Video.Colorimetry,
			AviContentType:  reading.Video.AVIContentType,
		}
	}

	if reading.Picture != nil {
		out.Picture = &lgtvv1.PictureSettings{
			PictureMode:           reading.Picture.PictureMode,
			DynamicRange:          reading.Picture.DynamicRange,
			Input:                 reading.Picture.Input,
			Backlight:             reading.Picture.Backlight,
			Contrast:              reading.Picture.Contrast,
			Brightness:            reading.Picture.Brightness,
			Sharpness:             reading.Picture.Sharpness,
			ColorTemperature:      reading.Picture.ColorTemperature,
			ColorGamut:            reading.Picture.ColorGamut,
			EnergySaving:          reading.Picture.EnergySaving,
			HdrDynamicToneMapping: reading.Picture.HDRDynamicToneMapping,
		}
	}

	if reading.OLED != nil {
		out.Oled = &lgtvv1.OledPanelHealth{
			TotalUsageHours:          reading.OLED.TotalUsageHours,
			PanelTemperatureCelsius:  reading.OLED.PanelTemperatureCelsius,
			ShortRefreshCount:        reading.OLED.ShortRefreshCount,
			ShortRefreshLastHours:    reading.OLED.ShortRefreshLastHours,
			ShortRefreshIntervalHours: reading.OLED.ShortRefreshIntervalHrs,
			LongRefreshCount:         reading.OLED.LongRefreshCount,
			LongRefreshLastHours:     reading.OLED.LongRefreshLastHours,
			LongRefreshIntervalHours: reading.OLED.LongRefreshIntervalHours,
		}
	}

	if reading.Audio != nil {
		out.Audio = &lgtvv1.AudioOutputStatus{
			Volume:      reading.Audio.Volume,
			MaxVolume:   reading.Audio.MaxVolume,
			Muted:       reading.Audio.Muted,
			SoundOutput: reading.Audio.SoundOutput,
		}
	}

	for _, in := range reading.Inputs {
		out.Inputs = append(out.Inputs, &lgtvv1.ExternalInputPort{
			Id:            in.ID,
			Label:         in.Label,
			Port:          in.Port,
			AppId:         in.AppID,
			Connected:     in.Connected,
			SignalPresent: in.SignalPresent,
			Active:        in.Active,
		})
	}

	return out
}

func toProtoPowerState(state PowerState) lgtvv1.TelevisionPowerState {
	switch state {
	case PowerStateOff:
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_OFF
	case PowerStateActive:
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE
	case PowerStateScreenOff:
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_SCREEN_OFF
	case PowerStateActiveStandby:
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE_STANDBY
	case PowerStateSuspend:
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_SUSPEND
	default:
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_UNSPECIFIED
	}
}
