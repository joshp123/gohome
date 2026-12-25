package weheat

import (
	"context"
	"encoding/json"

	weheatv1 "github.com/joshp123/gohome/proto/gen/plugins/weheat/v1"
	weheatapi "github.com/joshp123/weheat-golang"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type service struct {
	weheatv1.UnimplementedWeheatServiceServer
	client *Client
}

func RegisterWeheatService(server *grpc.Server, client *Client) {
	weheatv1.RegisterWeheatServiceServer(server, &service{client: client})
}

func (s *service) ListHeatPumps(ctx context.Context, req *weheatv1.ListHeatPumpsRequest) (*weheatv1.ListHeatPumpsResponse, error) {
	pumps, err := s.client.ListHeatPumps(ctx, req.State)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list heat pumps: %v", err)
	}

	resp := &weheatv1.ListHeatPumpsResponse{}
	for _, pump := range pumps {
		resp.HeatPumps = append(resp.HeatPumps, toHeatPump(pump))
	}
	return resp, nil
}

func (s *service) GetLatestTelemetry(ctx context.Context, req *weheatv1.GetLatestTelemetryRequest) (*weheatv1.GetLatestTelemetryResponse, error) {
	heatPumpID, err := s.heatPumpOrFirst(ctx, req.GetHeatPumpId())
	if err != nil {
		return nil, err
	}
	entry, err := s.client.LatestLog(ctx, heatPumpID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get latest telemetry: %v", err)
	}
	telemetry := &weheatv1.HeatPumpTelemetry{
		HeatPumpId:                entry.HeatPumpID,
		Online:                    entry.IsOnline,
		WaterOutCelsius:           entry.TWaterOut,
		WaterInCelsius:            entry.TWaterIn,
		WaterHouseInCelsius:       entry.TWaterHouseIn,
		WaterSetpointCelsius:      entry.TThermostatSetpoint,
		OutsideAirCelsius:         entry.TAirIn,
		ExhaustAirCelsius:         entry.TAirOut,
		TankTopCelsius:            entry.T1,
		TankBottomCelsius:         entry.T2,
		TankTargetCelsius:         entry.DhwTargetTemperature,
		RoomCelsius:               unless(entry.TRoom, thermostatNoReading),
		RoomTargetCelsius:         unless(entry.TRoomTarget, thermostatNoReading),
		CompressorRpm:             entry.RPM,
		WaterPumpActive:           entry.ControlBridgeStatusDecodedWaterPump,
		DhwValveActive:            entry.ControlBridgeStatusDecodedDHWValve,
		ElectricHeaterActive:      entry.ControlBridgeStatusDecodedElectricHeater,
		OperatingStateCode:        toInt32(entry.State),
		ElectricityInWatts:        toInt32(entry.CMMassPowerIn),
		HeatOutWatts:              toInt32(entry.CMMassPowerOut),
		CentralHeatingFlowPercent: toInt32(unless(entry.CentralHeatingFlow, flowNoReading)),
		DhwFlowPercent:            toInt32(unless(entry.DHWFlow, flowNoReading)),
		ErrorCode:                 toInt32(entry.Error),
	}
	if !entry.Timestamp.IsZero() {
		telemetry.ObservedAt = timestamppb.New(entry.Timestamp)
	}
	return &weheatv1.GetLatestTelemetryResponse{Telemetry: telemetry}, nil
}

func (s *service) GetEnergySummary(ctx context.Context, req *weheatv1.GetEnergySummaryRequest) (*weheatv1.GetEnergySummaryResponse, error) {
	heatPumpID, err := s.heatPumpOrFirst(ctx, req.GetHeatPumpId())
	if err != nil {
		return nil, err
	}
	totals, err := s.client.EnergyTotals(ctx, heatPumpID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get energy summary: %v", err)
	}
	return &weheatv1.GetEnergySummaryResponse{
		Summary: &weheatv1.HeatPumpEnergySummary{
			HeatPumpId:                               totals.HeatPumpID,
			ElectricityInHeatingKwh:                  totals.TotalEInHeating,
			ElectricityInDhwKwh:                      totals.TotalEInDHW,
			ElectricityInStandbyKwh:                  totals.TotalEInStandby,
			ElectricityInHeatingDefrostKwh:           totals.TotalEInHeatingDefrost,
			ElectricityInDhwDefrostKwh:               totals.TotalEInDHWDefrost,
			ElectricityInCoolingKwh:                  totals.TotalEInCooling,
			HeatOutHeatingKwh:                        totals.TotalEOutHeating,
			HeatOutDhwKwh:                            totals.TotalEOutDHW,
			HeatOutHeatingDefrostKwh:                 totals.TotalEOutHeatingDefrost,
			HeatOutDhwDefrostKwh:                     totals.TotalEOutDHWDefrost,
			HeatOutCoolingKwh:                        totals.TotalEOutCooling,
			IndoorUnitElectricityInHeatingKwh:        totals.TotalEInIUHeating,
			IndoorUnitElectricityInDhwKwh:            totals.TotalEInIUDhw,
			IndoorUnitElectricityInStandbyKwh:        totals.TotalEInIUStandby,
			IndoorUnitElectricityInHeatingDefrostKwh: totals.TotalEInIUHeatingDefrost,
			IndoorUnitElectricityInDhwDefrostKwh:     totals.TotalEInIUDhwDefrost,
			IndoorUnitElectricityInCoolingKwh:        totals.TotalEInIUCooling,
		},
	}, nil
}

func (s *service) GetLatestLog(ctx context.Context, req *weheatv1.GetLatestLogRequest) (*weheatv1.GetLatestLogResponse, error) {
	log, err := s.client.LatestLog(ctx, req.GetHeatPumpId())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get latest log: %v", err)
	}
	payload, err := json.Marshal(log)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "marshal latest log: %v", err)
	}
	return &weheatv1.GetLatestLogResponse{Json: string(payload)}, nil
}

func (s *service) GetLogViews(ctx context.Context, req *weheatv1.GetLogViewsRequest) (*weheatv1.GetLogViewsResponse, error) {
	views, err := s.client.LogViews(ctx, req.GetHeatPumpId(), req.GetQuery())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get log views: %v", err)
	}
	resp := &weheatv1.GetLogViewsResponse{}
	for _, entry := range views {
		resp.Json = append(resp.Json, string(entry))
	}
	return resp, nil
}

func (s *service) GetEnergyLogs(ctx context.Context, req *weheatv1.GetEnergyLogsRequest) (*weheatv1.GetEnergyLogsResponse, error) {
	logs, err := s.client.EnergyLogs(ctx, req.GetHeatPumpId(), req.GetQuery())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get energy logs: %v", err)
	}
	resp := &weheatv1.GetEnergyLogsResponse{}
	for _, entry := range logs {
		payload, err := json.Marshal(entry)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "marshal energy log: %v", err)
		}
		resp.Json = append(resp.Json, string(payload))
	}
	return resp, nil
}

func toHeatPump(pump weheatapi.ReadAllHeatPump) *weheatv1.HeatPump {
	proto := &weheatv1.HeatPump{
		HeatPumpId:      pump.ID,
		Name:            pump.Name,
		SerialNumber:    pump.SerialNumber,
		FirmwareVersion: pump.FirmwareVersion,
	}
	if pump.Model != nil {
		name := weheatapi.HeatPumpModelName(*pump.Model)
		proto.Model, proto.ModelName = toInt32(pump.Model), &name
	}
	proto.State = toInt32(&pump.State)
	proto.Status = toInt32(pump.Status)
	proto.BoilerType = toInt32(pump.BoilerType)
	if pump.DHWType != nil {
		hasDHW := *pump.DHWType == weheatapi.DhwTypeAvailable
		proto.DhwType, proto.HasDhw = toInt32(pump.DHWType), &hasDHW
	}
	return proto
}

// heatPumpOrFirst lets a caller with one heat pump leave its id out.
func (s *service) heatPumpOrFirst(ctx context.Context, requested string) (string, error) {
	if requested != "" {
		return requested, nil
	}
	pumps, err := s.client.ListHeatPumps(ctx, nil)
	if err != nil {
		return "", status.Errorf(codes.Internal, "list heat pumps: %v", err)
	}
	if len(pumps) == 0 {
		return "", status.Error(codes.NotFound, "no heat pumps found")
	}
	return pumps[0].ID, nil
}

// unless drops the value the vendor sends for "no reading".
func unless[T comparable](value *T, noReading T) *T {
	if value == nil || *value == noReading {
		return nil
	}
	return value
}

func toInt32[T ~int](value *T) *int32 {
	if value == nil {
		return nil
	}
	converted := int32(*value)
	return &converted
}
