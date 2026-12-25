package core

import (
	"context"
	"testing"

	registryv1 "github.com/joshp123/gohome/proto/gen/registry/v1"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
)

type stubPlugin struct{ collector prometheus.Collector }

func (stubPlugin) ID() string                           { return "example" }
func (stubPlugin) Manifest() Manifest                   { return Manifest{} }
func (stubPlugin) AgentsMD() string                     { return "" }
func (stubPlugin) RegisterGRPC(*grpc.Server)            {}
func (p stubPlugin) Collectors() []prometheus.Collector { return []prometheus.Collector{p.collector} }
func (stubPlugin) Health() HealthStatus                 { return HealthHealthy }
func (stubPlugin) HealthMessage() string                { return "" }

// A plugin is healthy once its source has been read, not once it has been built.
func TestRegistryHealthFollowsTheSource(t *testing.T) {
	scrape := prometheus.NewGauge(prometheus.GaugeOpts{Name: "gohome_example_scrape_success", Help: "h"})
	plugins := ObservePlugins([]Plugin{stubPlugin{gauges{scrape}}})
	service := NewRegistryService(plugins)
	summary := func() *registryv1.PluginSummary {
		resp, err := service.ListPlugins(context.Background(), &registryv1.ListPluginsRequest{})
		if err != nil || len(resp.Plugins) != 1 {
			t.Fatalf("ListPlugins = %v, %v", resp, err)
		}
		return resp.Plugins[0]
	}
	scrapeOnce := func() {
		if _, err := MetricsRegistry(plugins).Gather(); err != nil {
			t.Fatal(err)
		}
	}

	if got := summary(); got.Status != string(HealthDegraded) || got.LastSuccess != nil {
		t.Fatalf("before any read: %v", got)
	}
	scrape.Set(1)
	scrapeOnce()
	good := summary()
	if good.Status != string(HealthHealthy) || good.LastSuccess == nil {
		t.Fatalf("after a good read: %v", good)
	}
	scrape.Set(0)
	scrapeOnce()
	if got := summary(); got.Status != string(HealthDegraded) || !got.LastSuccess.AsTime().Equal(good.LastSuccess.AsTime()) {
		t.Fatalf("after a failed read: %v, want DEGRADED with the last good read kept", got)
	}
}

func TestRequireCompiled(t *testing.T) {
	compiled := []Plugin{stubPlugin{}}
	if err := RequireCompiled(compiled, []string{"example"}); err != nil {
		t.Fatal(err)
	}
	if err := RequireCompiled(compiled, []string{"example", "missing"}); err == nil {
		t.Fatal("a configured plugin missing from the build was accepted")
	}
}
