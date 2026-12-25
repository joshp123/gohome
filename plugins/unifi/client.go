package unifi

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	unifiv1 "github.com/joshp123/gohome/proto/gen/plugins/unifi/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// Less than the 12 seconds VictoriaMetrics gives a scrape.
	unifiRequestTimeout    = 10 * time.Second
	weakSignalThresholdDBM = -75.0
)

// ClientConfig holds authentication and TLS settings for a UniFi controller.
type ClientConfig struct {
	BaseURL         string
	CredentialsFile string
	Site            string
	TLSCertSHA256   string // empty trusts the system's certificate authorities
}

type httpStatusError struct {
	path       string
	statusCode int
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("unifi %s returned HTTP %d", e.path, e.statusCode)
}

// Client performs read-only telemetry reads against a local UniFi OS / Network controller.
type Client struct {
	baseURL         string
	site            string
	credentialsFile string
	httpClient      *http.Client

	sessionMu    sync.Mutex
	sessionValid bool
	csrfToken    string

	nowFunc func() time.Time
}

func NewClient(cfg ClientConfig) (*Client, error) {
	trimmedURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if trimmedURL == "" {
		return nil, fmt.Errorf("unifi base_url is required")
	}
	parsed, err := url.Parse(trimmedURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("unifi base_url %q must be an http(s) origin", cfg.BaseURL)
	}
	credentialsFile := strings.TrimSpace(cfg.CredentialsFile)
	if credentialsFile == "" {
		return nil, fmt.Errorf("unifi credentials_file is required")
	}
	trimmedSite := strings.TrimSpace(cfg.Site)
	if trimmedSite == "" {
		trimmedSite = "default"
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if fingerprint := strings.TrimSpace(cfg.TLSCertSHA256); fingerprint != "" {
		transport.TLSClientConfig, err = pinnedTLSConfig(fingerprint)
		if err != nil {
			return nil, err
		}
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("create cookie jar: %w", err)
	}

	return &Client{
		baseURL:         trimmedURL,
		site:            trimmedSite,
		credentialsFile: credentialsFile,
		nowFunc:         time.Now,
		httpClient: &http.Client{
			Timeout:   unifiRequestTimeout,
			Transport: transport,
			Jar:       jar,
		},
	}, nil
}

// pinnedTLSConfig accepts exactly one leaf certificate, whoever signed it.
func pinnedTLSConfig(fingerprint string) (*tls.Config, error) {
	expected, err := hex.DecodeString(strings.ReplaceAll(fingerprint, ":", ""))
	if err != nil || len(expected) != sha256.Size {
		return nil, fmt.Errorf("unifi tls_cert_sha256 must be 64 hex characters")
	}
	return &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // VerifyPeerCertificate checks the fingerprint instead
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return fmt.Errorf("unifi peer presented no TLS certificate")
			}
			sum := sha256.Sum256(rawCerts[0])
			if !bytes.Equal(sum[:], expected) {
				return fmt.Errorf("unifi TLS certificate fingerprint mismatch: got %x", sum)
			}
			return nil
		},
	}, nil
}

// FetchSiteSummary reads the controller, LAN, Wi-Fi, WAN and adopted devices. It returns the connected clients apart from
// the summary, because the RPC does not list the people on the network.
func (c *Client) FetchSiteSummary(ctx context.Context) (*unifiv1.SiteSummary, []NetworkClientTelemetry, error) {
	summary := &unifiv1.SiteSummary{
		Site:       c.site,
		ObservedAt: timestamppb.New(c.nowFunc()),
	}

	var sys systemResponse
	if err := c.getJSON(ctx, "/api/system", &sys); err != nil {
		log.Printf("unifi controller name read failed: %v", err)
	}
	summary.ControllerName = sys.Name
	summary.HardwareShortname = sys.Hardware.Shortname

	sitePath := "/proxy/network/api/s/" + url.PathEscape(c.site)
	v2SitePath := "/proxy/network/v2/api/site/" + url.PathEscape(c.site)

	var health healthEnvelope
	if err := c.getJSON(ctx, sitePath+"/stat/health", &health); err != nil {
		return nil, nil, err
	}

	var devices deviceEnvelope
	if err := c.getJSON(ctx, sitePath+"/stat/device", &devices); err != nil {
		return nil, nil, err
	}

	var clientEntries []clientWireEntry
	var staEnvelope clientEnvelope
	v2Err := c.getJSON(ctx, v2SitePath+"/clients/active", &clientEntries)
	staErr := c.getJSON(ctx, sitePath+"/stat/sta", &staEnvelope)
	if v2Err != nil {
		if staErr != nil {
			return nil, nil, staErr
		}
		clientEntries = staEnvelope.Data
	} else if staErr != nil {
		log.Printf("unifi client retry counters read failed: %v", staErr)
	} else {
		// Enrich v2 active clients with raw monotonic tx_retries from stat/sta (omitted in v2).
		txRetriesByMAC := make(map[string]*uint64, len(staEnvelope.Data))
		for _, sta := range staEnvelope.Data {
			mac := strings.ToLower(strings.TrimSpace(sta.MAC))
			if mac != "" && sta.TxRetries != nil {
				txRetriesByMAC[mac] = sta.TxRetries
			}
		}
		for i := range clientEntries {
			mac := strings.ToLower(strings.TrimSpace(clientEntries[i].MAC))
			if clientEntries[i].TxRetries == nil {
				if r, ok := txRetriesByMAC[mac]; ok {
					clientEntries[i].TxRetries = r
				}
			}
		}
	}

	// Best-effort enriched DHCP pool stats (Network v2); gracefully omitted if unavailable.
	var enrichedLAN []lanEnrichedWire
	_ = c.getJSON(ctx, v2SitePath+"/lan/enriched-configuration", &enrichedLAN)

	clients := populateClients(summary, clientEntries)
	populateDevicesAndInterfaces(summary, devices.Data, health.Data, enrichedLAN)
	return summary, clients, nil
}

// FetchSpeedtestHistory reads stored historical WAN speedtests from UniFi Network v2.
func (c *Client) FetchSpeedtestHistory(ctx context.Context) ([]*unifiv1.WanSpeedtestSample, error) {
	v2SitePath := "/proxy/network/v2/api/site/" + url.PathEscape(c.site)
	body, err := c.get(ctx, v2SitePath+"/speedtest")
	if err != nil {
		return nil, err
	}
	var entries []speedtestHistoryWire
	if err := json.Unmarshal(body, &entries); err != nil {
		var envelope struct {
			Data []speedtestHistoryWire `json:"data"`
		}
		if err2 := json.Unmarshal(body, &envelope); err2 != nil {
			return nil, fmt.Errorf("parse unifi speedtest history: %w", err)
		}
		entries = envelope.Data
	}

	samples := make([]*unifiv1.WanSpeedtestSample, 0, len(entries))
	for _, entry := range entries {
		runAt := normalizeTimestamp(entry.Time)
		if runAt.IsZero() {
			continue
		}
		down := cmp.Or(entry.DownloadMbps, entry.XputDownload)
		up := cmp.Or(entry.UploadMbps, entry.XputUpload)
		if down == nil || up == nil {
			continue
		}
		samples = append(samples, &unifiv1.WanSpeedtestSample{
			RunAt:                     timestamppb.New(runAt),
			DownloadMegabitsPerSecond: *down,
			UploadMegabitsPerSecond:   *up,
			LatencyMilliseconds:       cmp.Or(entry.LatencyMs, entry.Latency),
			ServerCity:                entry.City,
			ServerCountry:             entry.Country,
		})
	}
	sort.Slice(samples, func(i, j int) bool {
		return samples[i].RunAt.AsTime().Before(samples[j].RunAt.AsTime())
	})
	return samples, nil
}

// populateClients counts the clients into the summary and returns them one by one, in order of MAC address.
func populateClients(summary *unifiv1.SiteSummary, clients []clientWireEntry) []NetworkClientTelemetry {
	bandAgg := make(map[string]*unifiv1.WifiBandClientSummary)
	seenMAC := make(map[string]struct{}, len(clients))
	parsed := make([]NetworkClientTelemetry, 0, len(clients))

	for _, sta := range clients {
		if sta.IsWired {
			summary.WiredClients++
		} else {
			summary.WirelessClients++
			band := normalizeBand(sta.Radio)
			if band != "" {
				agg, ok := bandAgg[band]
				if !ok {
					agg = &unifiv1.WifiBandClientSummary{Band: band}
					bandAgg[band] = agg
				}
				agg.ActiveClients++
				if sta.Signal != nil && *sta.Signal < 0 {
					if *sta.Signal <= weakSignalThresholdDBM {
						agg.WeakSignalClients++
					}
					if agg.MinSignalDbm == nil || *sta.Signal < *agg.MinSignalDbm {
						agg.MinSignalDbm = sta.Signal
					}
				}
				if sta.Anomalies != nil {
					agg.Anomalies += *sta.Anomalies
				}
			}
		}

		mac := strings.ToLower(strings.TrimSpace(sta.MAC))
		if mac == "" {
			continue
		}
		if _, dup := seenMAC[mac]; dup {
			continue
		}
		seenMAC[mac] = struct{}{}

		// Normalize UniFi controller counters to client perspective:
		// controller tx_bytes = router->client (client download);
		// controller rx_bytes = client->router (client upload).
		var downBytes, upBytes *uint64
		if sta.IsWired {
			downBytes = cmp.Or(sta.TxBytes, sta.WiredTxBytes)
			upBytes = cmp.Or(sta.RxBytes, sta.WiredRxBytes)
		} else {
			downBytes = sta.TxBytes
			upBytes = sta.RxBytes
		}

		entry := NetworkClientTelemetry{
			MAC:           mac,
			Name:          resolveClientName(sta, mac),
			IsWired:       sta.IsWired,
			UptimeSeconds: nonNegative(sta.Uptime),
			DownloadBytes: downBytes,
			UploadBytes:   upBytes,
			Anomalies:     sta.Anomalies,
		}
		if sta.IsWired {
			entry.SwitchPort = positive(sta.SwPort)
			entry.WiredSpeedMegabits = positive(sta.WiredRateMbps)
		} else {
			entry.Band = normalizeBand(sta.Radio)
			entry.SSID = strings.TrimSpace(sta.ESSID)
			entry.SignalDBM = sanitizeSignal(sta.Signal)
			entry.SNRDB = positive(sta.RSSI)
			entry.TxRateMegabits = kbpsToMbps(sta.TxRateKbps)
			entry.RxRateMegabits = kbpsToMbps(sta.RxRateKbps)
			entry.TxRetriesPercent = nonNegative(sta.WifiTxRetriesPercent)
			entry.TxRetries = sta.TxRetries
			entry.TxAttempts = sta.WifiTxAttempts
			entry.NSS = parseMIMOStreams(sta.MIMO, sta.NSS)
			entry.TxMCS = cmp.Or(sta.TxMCSIndex, sta.TxMCS)
			entry.ChannelWidthMegahertz = positive(sta.ChannelWidth)
			entry.SatisfactionPercent = nonNegative(cmp.Or(sta.WifiExperienceScore, sta.Satisfaction))
		}
		parsed = append(parsed, entry)
	}

	nameCounts := make(map[string]int, len(parsed))
	for _, client := range parsed {
		nameCounts[client.Name]++
	}
	for i := range parsed {
		if nameCounts[parsed[i].Name] > 1 {
			parsed[i].Name = nameWithMACSuffix(parsed[i].Name, parsed[i].MAC)
		}
	}

	sort.Slice(parsed, func(i, j int) bool {
		return parsed[i].MAC < parsed[j].MAC
	})
	bands := make([]string, 0, len(bandAgg))
	for band := range bandAgg {
		bands = append(bands, band)
	}
	sort.Strings(bands)
	for _, band := range bands {
		summary.WifiBandSummaries = append(summary.WifiBandSummaries, bandAgg[band])
	}
	return parsed
}

func resolveClientName(sta clientWireEntry, mac string) string {
	for _, candidate := range []string{sta.DisplayName, sta.Name, sta.Hostname, sta.OUI} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return mac
}

// nameWithMACSuffix tells two things with the same name apart by the last two octets of their MAC address.
func nameWithMACSuffix(name, mac string) string {
	octets := strings.Split(strings.ToLower(mac), ":")
	suffix := strings.Join(octets[max(0, len(octets)-2):], ":")
	if strings.HasSuffix(strings.ToLower(name), suffix) {
		return name
	}
	return name + " " + suffix
}

func populateDevicesAndInterfaces(
	summary *unifiv1.SiteSummary,
	devices []deviceWireEntry,
	healthEntries []healthWireEntry,
	enrichedLAN []lanEnrichedWire,
) {
	var wanHealth *healthWireEntry
	var wwwHealth *healthWireEntry
	for i := range healthEntries {
		switch healthEntries[i].Subsystem {
		case "wan":
			wanHealth = &healthEntries[i]
		case "www":
			wwwHealth = &healthEntries[i]
		}
	}

	type dhcpPool struct {
		enabled     bool
		active, max *uint64
	}
	dhcpByName := make(map[string]dhcpPool)
	for _, entry := range enrichedLAN {
		name := strings.TrimSpace(entry.Configuration.Name)
		if name == "" {
			name = strings.TrimSpace(entry.Name)
		}
		if name == "" {
			continue
		}
		active := cmp.Or(entry.Statistics.DHCPActiveLeases, entry.Details.DHCPActiveLeases, entry.DHCPActiveLeases)
		maxLeases := cmp.Or(entry.Statistics.DHCPMaxLeases, entry.Details.DHCPMaxLeases, entry.DHCPMaxLeases)
		dhcpByName[name] = dhcpPool{enabled: entry.Configuration.Enabled, active: active, max: maxLeases}
	}

	seenSubnets := make(map[string]struct{})

	deviceName := func(dev deviceWireEntry) string { return cmp.Or(strings.TrimSpace(dev.Name), dev.Model) }
	nameCounts := make(map[string]int, len(devices))
	for _, dev := range devices {
		nameCounts[deviceName(dev)]++
	}
	for _, dev := range devices {
		devName := deviceName(dev)
		if nameCounts[devName] > 1 {
			devName = nameWithMACSuffix(devName, dev.MAC)
		}

		summary.Devices = append(summary.Devices, &unifiv1.NetworkDevice{
			Name:                devName,
			Model:               dev.Model,
			DeviceType:          dev.Type,
			Version:             dev.Version,
			Online:              dev.State == 1,
			UptimeSeconds:       dev.Uptime,
			CpuPercent:          parseFloatString(dev.SystemStats.CPU),
			MemoryPercent:       parseFloatString(dev.SystemStats.Mem),
			LoadAverage_1M:      parseFloatString(dev.SysStats.LoadAvg1),
			LoadAverage_5M:      parseFloatString(dev.SysStats.LoadAvg5),
			LoadAverage_15M:     parseFloatString(dev.SysStats.LoadAvg15),
			Temperatures:        extractTemperatures(dev),
			ActiveClients:       dev.NumSta,
			SatisfactionPercent: nonNegative(dev.Satisfaction),
		})

		// LAN switch ports. The WAN port is counted under WAN.
		for _, port := range dev.PortTable {
			if port.IsUplink || strings.EqualFold(port.NetworkName, "wan") {
				continue
			}
			summary.LanPorts = append(summary.LanPorts, &unifiv1.SwitchPortTelemetry{
				DeviceName:             devName,
				PortIndex:              port.PortIdx,
				Name:                   port.Name,
				InterfaceName:          port.IfName,
				Up:                     port.Up,
				SpeedMegabitsPerSecond: port.Speed,
				FullDuplex:             port.FullDuplex,
				RxBytes:                port.RxBytes,
				TxBytes:                port.TxBytes,
				RxDropped:              port.RxDropped,
				TxDropped:              port.TxDropped,
				RxErrors:               port.RxErrors,
				TxErrors:               port.TxErrors,
			})
		}

		// LAN subnets & DHCP pool utilization.
		for _, netw := range dev.NetworkTable {
			name := strings.TrimSpace(netw.Name)
			if name == "" {
				continue
			}
			if _, exists := seenSubnets[name]; exists {
				continue
			}
			seenSubnets[name] = struct{}{}
			active := netw.ActiveDHCPLeaseCount
			var maxLeases *uint64
			if enriched, ok := dhcpByName[name]; ok {
				if enriched.active != nil {
					active = enriched.active
				}
				maxLeases = enriched.max
			}
			summary.LanSubnets = append(summary.LanSubnets, &unifiv1.SubnetTelemetry{
				Name:             name,
				Up:               netw.Up,
				DhcpLeasesActive: active,
				DhcpLeasesMax:    maxLeases,
			})
		}

		// Wi-Fi radios: prefer actual running channel from radio_table_stats, merged with width/power from radio_table.
		radioCfgByName := make(map[string]radioWireEntry, len(dev.RadioTable))
		for _, r := range dev.RadioTable {
			radioCfgByName[r.Name] = r
		}
		for _, rs := range dev.RadioTableStats {
			band := normalizeBand(rs.Radio)
			if band == "" {
				continue
			}
			cfg := radioCfgByName[rs.Name]
			channel := rs.Channel
			if channel == nil {
				channel = parseUint32Raw(cfg.Channel)
			}
			width := parseUint32Raw(cfg.HT)
			txPower := rs.TxPower
			if txPower == nil {
				txPower = parseFloatRaw(cfg.TxPower)
			}
			// Derive interference if controller omits cu_interf.
			cuInterf := rs.CuInterf
			if cuInterf == nil && rs.CuTotal != nil && rs.CuSelfTx != nil && rs.CuSelfRx != nil {
				derived := *rs.CuTotal - *rs.CuSelfTx - *rs.CuSelfRx
				if derived < 0 {
					derived = 0
				}
				cuInterf = &derived
			}
			summary.WifiRadios = append(summary.WifiRadios, &unifiv1.WifiRadioTelemetry{
				DeviceName:                            devName,
				Band:                                  band,
				Channel:                               channel,
				ChannelWidthMegahertz:                 width,
				TxPowerDbm:                            txPower,
				ChannelUtilizationTotalPercent:        rs.CuTotal,
				ChannelUtilizationSelfTxPercent:       rs.CuSelfTx,
				ChannelUtilizationSelfRxPercent:       rs.CuSelfRx,
				ChannelUtilizationInterferencePercent: cuInterf,
				TxRetriesPercent:                      rs.TxRetriesPct,
				ActiveClients:                         rs.NumSta,
			})
		}

		// Wi-Fi VAPs: use clean wifi_tx_dropped (not driver-offset tx_dropped).
		for _, vap := range dev.VapTable {
			band := normalizeBand(vap.Radio)
			ssid := strings.TrimSpace(vap.ESSID)
			if band == "" || ssid == "" {
				continue
			}
			summary.WifiVaps = append(summary.WifiVaps, &unifiv1.WifiVapTelemetry{
				DeviceName:          devName,
				Band:                band,
				Ssid:                ssid,
				Up:                  vap.Up || strings.EqualFold(vap.State, "RUN"),
				RxBytes:             vap.RxBytes,
				TxBytes:             vap.TxBytes,
				TxAttempts:          vap.WifiTxAttempts,
				TxRetries:           vap.TxRetries,
				TxDropped:           vap.WifiTxDropped,
				RxDropped:           vap.RxDropped,
				ActiveClients:       vap.NumSta,
				AvgClientSignalDbm:  sanitizeSignal(vap.AvgClientSignal),
				SatisfactionPercent: nonNegative(vap.Satisfaction),
			})
		}

		// The gateway is the device that reports wan1. Access points and switches have an uplink too.
		if summary.Wan == nil && dev.WAN1 != nil {
			wan := &unifiv1.WanTelemetry{
				DeviceName:                 devName,
				Up:                         dev.WAN1.Up,
				LinkSpeedMegabitsPerSecond: dev.WAN1.Speed,
				RxBytes:                    dev.WAN1.RxBytes,
				TxBytes:                    dev.WAN1.TxBytes,
				RxErrors:                   dev.WAN1.RxErrors,
				TxErrors:                   dev.WAN1.TxErrors,
			}
			if dev.Uplink != nil {
				wan.UptimeSeconds = dev.Uplink.Uptime
			}
			if wanHealth != nil {
				wan.IspName = wanHealth.ISPName
				wan.Asn = wanHealth.ASN
				if wanHealth.UptimeStats.WAN != nil && wanHealth.UptimeStats.WAN.Uptime != nil {
					wan.UptimeSeconds = wanHealth.UptimeStats.WAN.Uptime
				} else if wan.UptimeSeconds == nil && wanHealth.Uptime != nil {
					wan.UptimeSeconds = wanHealth.Uptime
				}
			}
			if wan.UptimeSeconds == nil && wwwHealth != nil && wwwHealth.Uptime != nil {
				wan.UptimeSeconds = wwwHealth.Uptime
			}
			if test := dev.SpeedtestStatus; test != nil && test.RunDate > 0 && test.XputDownload != nil && test.XputUpload != nil {
				wan.LatestSpeedtest = &unifiv1.WanSpeedtestSample{
					RunAt:                     timestamppb.New(normalizeTimestamp(test.RunDate)),
					DownloadMegabitsPerSecond: *test.XputDownload,
					UploadMegabitsPerSecond:   *test.XputUpload,
					LatencyMilliseconds:       test.Latency,
					ServerCity:                test.Server.City,
					ServerCountry:             test.Server.Country,
				}
			}
			summary.Wan = wan
		}
	}

	// Include any enriched DHCP subnets not listed in device.network_table.
	for name, enriched := range dhcpByName {
		if _, exists := seenSubnets[name]; exists {
			continue
		}
		summary.LanSubnets = append(summary.LanSubnets, &unifiv1.SubnetTelemetry{
			Name:             name,
			Up:               enriched.enabled,
			DhcpLeasesActive: enriched.active,
			DhcpLeasesMax:    enriched.max,
		})
	}
	sort.Slice(summary.LanSubnets, func(i, j int) bool {
		return summary.LanSubnets[i].Name < summary.LanSubnets[j].Name
	})
}

func extractTemperatures(dev deviceWireEntry) []*unifiv1.DeviceTemperature {
	seen := make(map[string]struct{})
	out := make([]*unifiv1.DeviceTemperature, 0, len(dev.Temperatures))
	for _, t := range dev.Temperatures {
		if t.Value == nil {
			continue
		}
		sensor := normalizeSensorName(t.Name)
		if _, exists := seen[sensor]; exists {
			continue
		}
		seen[sensor] = struct{}{}
		out = append(out, &unifiv1.DeviceTemperature{
			Sensor:  sensor,
			Celsius: *t.Value,
		})
	}
	if len(out) == 0 && dev.GeneralTemperature != nil {
		out = append(out, &unifiv1.DeviceTemperature{
			Sensor:  "general",
			Celsius: *dev.GeneralTemperature,
		})
	}
	return out
}

func sanitizeSignal(v *float64) *float64 {
	if v == nil || *v >= 0 {
		return nil
	}
	return v
}

func (c *Client) readCredentials() (string, string, error) {
	raw, err := os.ReadFile(c.credentialsFile)
	if err != nil {
		return "", "", fmt.Errorf("read unifi credentials file: %w", err)
	}
	line := strings.TrimSpace(string(raw))
	user, pass, ok := strings.Cut(line, ":")
	if !ok || strings.TrimSpace(user) == "" || pass == "" {
		return "", "", fmt.Errorf("unifi credentials file must contain username:password")
	}
	return strings.TrimSpace(user), pass, nil
}

func (c *Client) ensureSession(ctx context.Context, forceRefresh bool) (string, error) {
	c.sessionMu.Lock()
	defer c.sessionMu.Unlock()

	if c.sessionValid && !forceRefresh {
		return c.csrfToken, nil
	}

	user, pass, err := c.readCredentials()
	if err != nil {
		return "", err
	}

	payload, err := json.Marshal(struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Remember bool   `json:"rememberMe"`
	}{
		Username: user,
		Password: pass,
		Remember: true,
	})
	if err != nil {
		return "", fmt.Errorf("marshal unifi login payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/auth/login", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build unifi login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.sessionValid = false
		return "", fmt.Errorf("unifi login request failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		c.sessionValid = false
		return "", fmt.Errorf("unifi login failed with HTTP %d", resp.StatusCode)
	}

	c.csrfToken = resp.Header.Get("X-CSRF-Token")
	c.sessionValid = true
	return c.csrfToken, nil
}

func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	csrf, err := c.ensureSession(ctx, false)
	if err != nil {
		return nil, err
	}
	body, err := c.sendGET(ctx, path, csrf)
	if err == nil {
		return body, nil
	}
	var statusErr *httpStatusError
	if errors.As(err, &statusErr) && statusErr.statusCode == http.StatusUnauthorized {
		csrf, loginErr := c.ensureSession(ctx, true)
		if loginErr != nil {
			return nil, loginErr
		}
		return c.sendGET(ctx, path, csrf)
	}
	return nil, err
}

func (c *Client) sendGET(ctx context.Context, path, csrfToken string) ([]byte, error) {
	endpoint := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build unifi request %s: %w", path, err)
	}
	if csrfToken != "" {
		req.Header.Set("X-CSRF-Token", csrfToken)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch unifi %s: %w", path, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read unifi %s: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &httpStatusError{path: path, statusCode: resp.StatusCode}
	}
	return body, nil
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	body, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode unifi %s: %w", path, err)
	}
	return nil
}
