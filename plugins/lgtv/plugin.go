package lgtv

import (
	_ "embed"

	"github.com/joshp123/gohome/internal/core"
	"github.com/joshp123/gohome/internal/oauth"
	lgtvv1 "github.com/joshp123/gohome/proto/gen/plugins/lgtv/v1"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
)

//go:embed AGENTS.md
var agentsMD string

// Plugin reads power, signal, picture, OLED panel, and audio telemetry from a rooted LG webOS TV.
type Plugin struct {
	client        *Client
	health        core.HealthStatus
	healthMessage string
}

// NewPlugin constructs the LG webOS TV plugin when configured.
func NewPlugin(cfg *lgtvv1.LgtvConfig) (Plugin, bool) {
	if cfg == nil {
		return Plugin{}, false
	}
	client, err := NewClient(
		cfg.GetHost(),
		cfg.GetPort(),
		cfg.GetUser(),
		cfg.GetSshKeyFile(),
		cfg.GetHostKey(),
		cfg.GetName(),
	)
	if err != nil {
		return Plugin{health: core.HealthError, healthMessage: err.Error()}, true
	}
	return Plugin{client: client, health: core.HealthHealthy}, true
}

func (p Plugin) ID() string {
	return "lgtv"
}

func (p Plugin) Manifest() core.Manifest {
	return core.Manifest{
		PluginID:    "lgtv",
		DisplayName: "LG webOS TV",
		Version:     "0.1.0",
		Services:    []string{"gohome.plugins.lgtv.v1.LgtvService"},
	}
}

func (p Plugin) AgentsMD() string {
	return agentsMD
}

func (p Plugin) OAuthDeclaration() oauth.Declaration {
	return oauth.Declaration{}
}

func (p Plugin) RegisterGRPC(server *grpc.Server) {
	if p.client != nil {
		RegisterLgtvService(server, p.client)
	}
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
