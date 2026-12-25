package core

import (
	"context"
	"time"

	registryv1 "github.com/joshp123/gohome/proto/gen/registry/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// RegistryService provides plugin discovery to clients.
type RegistryService struct {
	registryv1.UnimplementedRegistryServer

	plugins []*ObservedPlugin
}

func NewRegistryService(plugins []*ObservedPlugin) *RegistryService {
	return &RegistryService{plugins: plugins}
}

func (r *RegistryService) ListPlugins(context.Context, *registryv1.ListPluginsRequest) (*registryv1.ListPluginsResponse, error) {
	resp := &registryv1.ListPluginsResponse{}
	for _, p := range r.plugins {
		manifest := p.Manifest()
		status, message, lastSuccess := p.SourceHealth()
		resp.Plugins = append(resp.Plugins, &registryv1.PluginSummary{
			PluginId:      p.ID(),
			DisplayName:   manifest.DisplayName,
			Version:       manifest.Version,
			Status:        string(status),
			HealthMessage: message,
			LastSuccess:   timestampIfSet(lastSuccess),
		})
	}
	return resp, nil
}

func (r *RegistryService) DescribePlugin(_ context.Context, req *registryv1.DescribePluginRequest) (*registryv1.DescribePluginResponse, error) {
	for _, p := range r.plugins {
		if p.ID() != req.PluginId {
			continue
		}
		manifest := p.Manifest()
		status, message, lastSuccess := p.SourceHealth()
		return &registryv1.DescribePluginResponse{Plugin: &registryv1.PluginDescriptor{
			PluginId:      p.ID(),
			DisplayName:   manifest.DisplayName,
			Version:       manifest.Version,
			Services:      manifest.Services,
			AgentsMd:      p.AgentsMD(),
			Status:        string(status),
			HealthMessage: message,
			LastSuccess:   timestampIfSet(lastSuccess),
		}}, nil
	}
	return &registryv1.DescribePluginResponse{}, nil
}

func timestampIfSet(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
