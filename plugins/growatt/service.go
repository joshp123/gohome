package growatt

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	v1 "github.com/joshp123/gohome/proto/gen/plugins/growatt/v1"
)

type service struct {
	v1.UnimplementedGrowattServiceServer
	client *Client
}

func RegisterGrowattService(server *grpc.Server, client *Client) {
	v1.RegisterGrowattServiceServer(server, &service{client: client})
}

func (s *service) ListPlants(ctx context.Context, _ *v1.ListPlantsRequest) (*v1.ListPlantsResponse, error) {
	plants, err := s.client.ListPlants(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list plants: %v", err)
	}

	resp := &v1.ListPlantsResponse{}
	for _, plant := range plants {
		resp.Plants = append(resp.Plants, plantProto(plant))
	}
	return resp, nil
}

func (s *service) GetPlantStatus(ctx context.Context, req *v1.GetPlantStatusRequest) (*v1.GetPlantStatusResponse, error) {
	plant, err := s.client.ResolvePlant(ctx, req.GetPlantId())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "resolve plant: %v", err)
	}

	energy, err := s.client.EnergyOverview(ctx, plant.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "energy overview: %v", err)
	}

	inverter := energy.Inverter
	reply := &v1.PlantStatus{
		Plant:            plantProto(plant),
		TodayEnergyKwh:   energy.TodayEnergyKWh,
		MonthlyEnergyKwh: energy.MonthlyEnergyKWh,
		YearlyEnergyKwh:  energy.YearlyEnergyKWh,
		TotalEnergyKwh:   energy.TotalEnergyKWh,
		Timezone:         energy.Timezone,
		LastUpdateTime:   inverter.readAt.Format(timeLayout),
	}
	if inverter.current() {
		reply.CurrentPowerWatts = &inverter.outputWatts
		reply.Inverter = inverter.telemetry
	}
	return &v1.GetPlantStatusResponse{Status: reply}, nil
}

func plantProto(plant Plant) *v1.Plant {
	return &v1.Plant{PlantId: plant.ID, Name: plant.Name, Status: plant.Status}
}
