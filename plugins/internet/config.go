package internet

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
)

const (
	defaultICMPIntervalSeconds     = 2
	defaultICMPTimeoutMilliseconds = 1500
	defaultDNSIntervalSeconds      = 30
	defaultHTTPSIntervalSeconds    = 30
	defaultHTTPSURL                = "https://1.1.1.1/cdn-cgi/trace"
	defaultHTTPSTargetName         = "cloudflare"
	defaultOutageThresholdSeconds  = 10
	defaultStateFile               = "/var/lib/gohome/internet-outages.json"
)

// ProbeTarget defines one ICMP target with its orthogonal role ("gateway" or "external").
type ProbeTarget struct {
	Name    string
	Address string
	Role    string
}

// RuntimeConfig holds validated runtime settings for the internet prober.
type RuntimeConfig struct {
	Targets         []ProbeTarget
	ICMPInterval    time.Duration
	ICMPTimeout     time.Duration
	DNSResolver     string
	DNSProbeDomains []string
	DNSInterval     time.Duration
	HTTPSURL        string
	HTTPSTargetName string
	HTTPSInterval   time.Duration
	OutageThreshold time.Duration
	StateFile       string
}

// ConfigFromProto validates and applies opinionated defaults to InternetConfig.
func ConfigFromProto(cfg *internetv1.InternetConfig) (RuntimeConfig, error) {
	if cfg == nil {
		return RuntimeConfig{}, fmt.Errorf("internet config is required")
	}

	var targets []ProbeTarget
	gw := strings.TrimSpace(cfg.GetGatewayAddress())
	if gw != "" {
		if ip := net.ParseIP(gw); ip == nil || ip.To4() == nil {
			return RuntimeConfig{}, fmt.Errorf("internet gateway_address %q must be a valid IPv4 address", gw)
		}
		targets = append(targets, ProbeTarget{
			Name:    "gateway",
			Address: gw,
			Role:    "gateway",
		})
	}

	if len(cfg.GetExternalTargets()) == 0 {
		targets = append(targets,
			ProbeTarget{Name: "cloudflare", Address: "1.1.1.1", Role: "external"},
			ProbeTarget{Name: "google", Address: "8.8.8.8", Role: "external"},
			ProbeTarget{Name: "quad9", Address: "9.9.9.9", Role: "external"},
		)
	} else {
		seen := make(map[string]struct{})
		for _, t := range cfg.GetExternalTargets() {
			name := strings.TrimSpace(t.GetName())
			addr := strings.TrimSpace(t.GetAddress())
			if name == "" || addr == "" {
				return RuntimeConfig{}, fmt.Errorf("internet external target requires name and address")
			}
			if ip := net.ParseIP(addr); ip == nil || ip.To4() == nil {
				return RuntimeConfig{}, fmt.Errorf("internet external target %q address %q must be IPv4", name, addr)
			}
			if _, dup := seen[name]; dup {
				return RuntimeConfig{}, fmt.Errorf("duplicate internet external target name %q", name)
			}
			seen[name] = struct{}{}
			targets = append(targets, ProbeTarget{
				Name:    name,
				Address: addr,
				Role:    "external",
			})
		}
	}

	icmpIntervalSec := cfg.GetIcmpIntervalSeconds()
	if icmpIntervalSec == 0 {
		icmpIntervalSec = defaultICMPIntervalSeconds
	}
	icmpTimeoutMs := cfg.GetIcmpTimeoutMilliseconds()
	if icmpTimeoutMs == 0 {
		icmpTimeoutMs = defaultICMPTimeoutMilliseconds
	}

	dnsResolver := strings.TrimSpace(cfg.GetDnsResolver())
	if dnsResolver == "" {
		dnsResolver = gw
	}
	if dnsResolver != "" {
		if ip := net.ParseIP(dnsResolver); ip == nil || ip.To4() == nil {
			return RuntimeConfig{}, fmt.Errorf("internet dns_resolver %q must be a valid IPv4 address", dnsResolver)
		}
	}

	var dnsDomains []string
	for _, d := range cfg.GetDnsProbeDomains() {
		trimmed := strings.TrimSpace(d)
		if trimmed != "" {
			dnsDomains = append(dnsDomains, trimmed)
		}
	}
	if len(dnsDomains) == 0 {
		dnsDomains = []string{"example.com", "cloudflare.com", "google.com"}
	}

	dnsIntervalSec := cfg.GetDnsIntervalSeconds()
	if dnsIntervalSec == 0 {
		dnsIntervalSec = defaultDNSIntervalSeconds
	}

	httpsURL := strings.TrimSpace(cfg.GetHttpsUrl())
	if httpsURL == "" {
		httpsURL = defaultHTTPSURL
	}
	parsedURL, err := url.Parse(httpsURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return RuntimeConfig{}, fmt.Errorf("internet https_url %q must be an http(s) URL", httpsURL)
	}
	httpsTargetName := strings.TrimSpace(cfg.GetHttpsTargetName())
	if httpsTargetName == "" {
		httpsTargetName = defaultHTTPSTargetName
	}
	httpsIntervalSec := cfg.GetHttpsIntervalSeconds()
	if httpsIntervalSec == 0 {
		httpsIntervalSec = defaultHTTPSIntervalSeconds
	}

	outageThresholdSec := cfg.GetOutageThresholdSeconds()
	if outageThresholdSec == 0 {
		outageThresholdSec = defaultOutageThresholdSeconds
	}

	stateFile := strings.TrimSpace(cfg.GetStateFile())
	if stateFile == "" {
		stateFile = defaultStateFile
	}

	return RuntimeConfig{
		Targets:         targets,
		ICMPInterval:    time.Duration(icmpIntervalSec) * time.Second,
		ICMPTimeout:     time.Duration(icmpTimeoutMs) * time.Millisecond,
		DNSResolver:     dnsResolver,
		DNSProbeDomains: dnsDomains,
		DNSInterval:     time.Duration(dnsIntervalSec) * time.Second,
		HTTPSURL:        httpsURL,
		HTTPSTargetName: httpsTargetName,
		HTTPSInterval:   time.Duration(httpsIntervalSec) * time.Second,
		OutageThreshold: time.Duration(outageThresholdSec) * time.Second,
		StateFile:       stateFile,
	}, nil
}
