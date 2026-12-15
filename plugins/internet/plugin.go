package internet

import (
	_ "embed"

	"github.com/joshp123/gohome/internal/core"
	"github.com/joshp123/gohome/internal/oauth"
	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
)

//go:embed AGENTS.md
var agentsMD string

// Plugin runs continuous lightweight active network probing (ICMP, DNS, HTTPS, outages).
type Plugin struct {
	prober        *Prober
	health        core.HealthStatus
	healthMessage string
}

// NewPlugin constructs and starts the internet prober plugin when configured.
func NewPlugin(cfg *internetv1.InternetConfig) (Plugin, bool) {
	if cfg == nil {
		return Plugin{}, false
	}
	runtimeCfg, err := ConfigFromProto(cfg)
	if err != nil {
		return Plugin{health: core.HealthError, healthMessage: err.Error()}, true
	}
	return Plugin{
		prober: NewProber(runtimeCfg),
		health: core.HealthHealthy,
	}, true
}

func (p Plugin) ID() string {
	return "internet"
}

func (p Plugin) Manifest() core.Manifest {
	return core.Manifest{
		PluginID:    "internet",
		DisplayName: "Internet and gateway prober",
		Version:     "0.1.0",
		Services:    []string{"gohome.plugins.internet.v1.InternetService"},
	}
}

func (p Plugin) AgentsMD() string {
	return agentsMD
}

func (p Plugin) OAuthDeclaration() oauth.Declaration {
	return oauth.Declaration{}
}

func (p Plugin) RegisterGRPC(server *grpc.Server) {
	if p.prober != nil {
		RegisterInternetService(server, p.prober)
	}
}

func (p Plugin) Collectors() []prometheus.Collector {
	if p.prober == nil {
		return nil
	}
	return []prometheus.Collector{NewMetricsCollector(p.prober)}
}

func (p Plugin) Health() core.HealthStatus {
	return p.health
}

func (p Plugin) HealthMessage() string {
	return p.healthMessage
}
