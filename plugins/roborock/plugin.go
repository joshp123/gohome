package roborock

import (
	"context"
	_ "embed"
	"log"
	"time"

	"github.com/joshp123/gohome/internal/core"
	"github.com/joshp123/gohome/internal/oauth"
	roborockv1 "github.com/joshp123/gohome/proto/gen/plugins/roborock/v1"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
)

//go:embed AGENTS.md
var agentsMD string

// Plugin implements the GoHome plugin contract.
type Plugin struct {
	client        *Client
	health        core.HealthStatus
	healthMessage string
}

// NewPlugin constructs a Roborock plugin from config.
func NewPlugin(cfg *roborockv1.RoborockConfig) (Plugin, bool) {
	if cfg == nil {
		return Plugin{}, false
	}

	runtimeCfg, err := ConfigFromProto(cfg)
	if err != nil {
		return Plugin{health: core.HealthError, healthMessage: err.Error()}, true
	}

	client, err := NewClient(runtimeCfg)
	if err != nil {
		return Plugin{health: core.HealthError, healthMessage: err.Error()}, true
	}

	go keepHomeDataFresh(client)

	return Plugin{client: client, health: core.HealthHealthy}, true
}

func keepHomeDataFresh(client *Client) {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := client.RefreshHomeData(ctx)
		cancel()
		if err != nil {
			log.Printf("roborock home data refresh failed: %v", err)
		}
		time.Sleep(10 * time.Minute)
	}
}

func (p Plugin) ID() string {
	return "roborock"
}

func (p Plugin) Manifest() core.Manifest {
	return core.Manifest{
		PluginID:    "roborock",
		DisplayName: "Roborock",
		Version:     "0.1.0",
		Services:    []string{"gohome.plugins.roborock.v1.RoborockService"},
	}
}

func (p Plugin) AgentsMD() string {
	return agentsMD
}

func (p Plugin) OAuthDeclaration() oauth.Declaration {
	return oauth.Declaration{Provider: "roborock"}
}

func (p Plugin) RegisterGRPC(server *grpc.Server) {
	RegisterRoborockService(server, p.client)
}

func (p Plugin) Collectors() []prometheus.Collector {
	if p.client == nil {
		return nil
	}
	return []prometheus.Collector{NewMetricsCollector(p.client)}
}

func (p Plugin) Health() core.HealthStatus {
	return p.health
}

func (p Plugin) HealthMessage() string {
	return p.healthMessage
}
