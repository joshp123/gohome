package internet

import (
	"fmt"
	"net"
	"strings"
	"time"

	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
)

const (
	icmpInterval = 2 * time.Second
	icmpTimeout  = 1500 * time.Millisecond

	dnsInterval = 30 * time.Second
	dnsTimeout  = 4 * time.Second

	httpsInterval   = 30 * time.Second
	httpsTimeout    = 5 * time.Second
	httpsTargetName = "cloudflare"
	httpsURL        = "https://1.1.1.1/cdn-cgi/trace"

	// Every external target must be unreachable for this long before it counts as an outage.
	outageThreshold = 10 * time.Second

	outageStateFile = "/var/lib/gohome/internet-outages.json"
)

var externalTargets = []ProbeTarget{
	{Name: "cloudflare", Address: "1.1.1.1", Role: "external"},
	{Name: "google", Address: "8.8.8.8", Role: "external"},
	{Name: "quad9", Address: "9.9.9.9", Role: "external"},
}

var dnsProbeDomains = []string{"example.com", "cloudflare.com", "google.com"}

// ProbeTarget is one ICMP target. Role is "gateway" or "external".
type ProbeTarget struct {
	Name    string
	Address string
	Role    string
}

type RuntimeConfig struct {
	Targets     []ProbeTarget
	DNSResolver string
	StateFile   string
}

func ConfigFromProto(cfg *internetv1.InternetConfig) (RuntimeConfig, error) {
	gateway := strings.TrimSpace(cfg.GetGatewayAddress())
	if !isIPv4(gateway) {
		return RuntimeConfig{}, fmt.Errorf("internet gateway_address must be an IPv4 address, not %q", gateway)
	}
	resolver := strings.TrimSpace(cfg.GetDnsResolver())
	if resolver == "" {
		resolver = gateway
	}
	if !isIPv4(resolver) {
		return RuntimeConfig{}, fmt.Errorf("internet dns_resolver must be an IPv4 address, not %q", resolver)
	}
	return RuntimeConfig{
		Targets:     append([]ProbeTarget{{Name: "gateway", Address: gateway, Role: "gateway"}}, externalTargets...),
		DNSResolver: resolver,
		StateFile:   outageStateFile,
	}, nil
}

func isIPv4(address string) bool {
	return net.ParseIP(address).To4() != nil
}
