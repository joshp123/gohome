package unifi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	unifiRequestTimeout    = 15 * time.Second
	weakSignalThresholdDBM = -75.0
	wanBucketSeconds       = 300
	wanBucketSettleSeconds = 45
	wanBucketMaxAge        = 10 * time.Minute
)

// ClientConfig holds authentication and TLS settings for a UniFi controller.
type ClientConfig struct {
	BaseURL            string
	APIKeyFile         string
	CredentialsFile    string
	Site               string
	InsecureSkipVerify bool
	TLSCertSHA256      string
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
	apiKeyFile      string
	credentialsFile string
	httpClient      *http.Client

	sessionMu    sync.Mutex
	sessionValid bool
	csrfToken    string

	wanBucketMu sync.Mutex
	wanBucket   *ClientWanTrafficBucket
	nowFunc     func() time.Time
}

// NewClient constructs a UniFi Network API client backed by either credentialsFile or apiKeyFile.
func NewClient(cfg ClientConfig) (*Client, error) {
	trimmedURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if trimmedURL == "" {
		return nil, fmt.Errorf("unifi base_url is required")
	}
	parsed, err := url.Parse(trimmedURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("unifi base_url %q must be an http(s) origin", cfg.BaseURL)
	}
	trimmedKey := strings.TrimSpace(cfg.APIKeyFile)
	trimmedCreds := strings.TrimSpace(cfg.CredentialsFile)
	if trimmedKey == "" && trimmedCreds == "" {
		return nil, fmt.Errorf("unifi credentials_file or api_key_file is required")
	}
	trimmedSite := strings.TrimSpace(cfg.Site)
	if trimmedSite == "" {
		trimmedSite = "default"
	}

	tlsCfg, err := buildTLSConfig(cfg.TLSCertSHA256, cfg.InsecureSkipVerify)
	if err != nil {
		return nil, err
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if tlsCfg != nil {
		transport.TLSClientConfig = tlsCfg
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("create cookie jar: %w", err)
	}

	return &Client{
		baseURL:         trimmedURL,
		site:            trimmedSite,
		apiKeyFile:      trimmedKey,
		credentialsFile: trimmedCreds,
		httpClient: &http.Client{
			Timeout:   unifiRequestTimeout,
			Transport: transport,
			Jar:       jar,
		},
	}, nil
}

func buildTLSConfig(certSHA256 string, insecureSkipVerify bool) (*tls.Config, error) {
	pinned := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(certSHA256), ":", ""))
	if pinned != "" {
		expected, err := hex.DecodeString(pinned)
		if err != nil || len(expected) != sha256.Size {
			return nil, fmt.Errorf("unifi tls_cert_sha256 must be 64 hex characters")
		}
		return &tls.Config{
			// Verified manually by leaf SHA-256 fingerprint in VerifyPeerCertificate.
			InsecureSkipVerify: true, //nolint:gosec // pinned leaf certificate fingerprint verification below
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
	if insecureSkipVerify {
		return &tls.Config{
			InsecureSkipVerify: true, //nolint:gosec // explicit opt-in for unpinned self-signed local UniFi controllers
		}, nil
	}
	return nil, nil
}

// Site returns the configured UniFi site name.
func (c *Client) Site() string {
	return c.site
}

// FetchSiteSummary reads controller identity, orthogonal LAN/Wi-Fi/WAN metrics, and adopted device stats.
func (c *Client) FetchSiteSummary(ctx context.Context) (SiteSummary, error) {
	now := time.Now().UTC()
	if c.nowFunc != nil {
		now = c.nowFunc().UTC()
	}
	summary := SiteSummary{
		Site:       c.site,
		ObservedAt: now,
	}

	var sys systemResponse
	if err := c.getJSON(ctx, "/api/system", &sys); err == nil {
		summary.ControllerName = sys.Name
		summary.HardwareShortname = sys.Hardware.Shortname
	}

	sitePath := "/proxy/network/api/s/" + url.PathEscape(c.site)
	v2SitePath := "/proxy/network/v2/api/site/" + url.PathEscape(c.site)

	var health healthEnvelope
	if err := c.getJSON(ctx, sitePath+"/stat/health", &health); err != nil {
		return SiteSummary{}, err
	}

	var devices deviceEnvelope
	if err := c.getJSON(ctx, sitePath+"/stat/device", &devices); err != nil {
		return SiteSummary{}, err
	}

	var clientEntries []clientWireEntry
	var staEnvelope clientEnvelope
	v2Err := c.getJSON(ctx, v2SitePath+"/clients/active", &clientEntries)
	staErr := c.getJSON(ctx, sitePath+"/stat/sta", &staEnvelope)
	if v2Err != nil {
		if staErr != nil {
			return SiteSummary{}, staErr
		}
		clientEntries = staEnvelope.Data
	} else if staErr == nil {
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

	populateClients(&summary, clientEntries)
	populateDevicesAndInterfaces(&summary, devices.Data, health.Data, enrichedLAN)
	summary.WanTrafficBucket = c.fetchSettledWanTrafficBucket(ctx, v2SitePath, summary.Clients, now)

	return summary, nil
}

// FetchSpeedtestHistory reads stored historical WAN speedtests from UniFi Network v2.
func (c *Client) FetchSpeedtestHistory(ctx context.Context) ([]WanSpeedtestSample, error) {
	v2SitePath := "/proxy/network/v2/api/site/" + url.PathEscape(c.site)
	body, err := c.fetchBytes(ctx, v2SitePath+"/speedtest")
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

	samples := make([]WanSpeedtestSample, 0, len(entries))
	for _, entry := range entries {
		runAt := normalizeTimestamp(entry.Time)
		if runAt.IsZero() {
			continue
		}
		down := firstFloat(entry.DownloadMbps, entry.XputDownload)
		up := firstFloat(entry.UploadMbps, entry.XputUpload)
		lat := firstFloat(entry.LatencyMs, entry.Latency)
		if down == nil || up == nil {
			continue
		}
		latVal := 0.0
		if lat != nil {
			latVal = *lat
		}
		samples = append(samples, WanSpeedtestSample{
			RunAt:                  runAt,
			DownloadMegabitsPerSec: *down,
			UploadMegabitsPerSec:   *up,
			LatencyMilliseconds:    latVal,
			ServerCity:             entry.City,
			ServerCountry:          entry.Country,
		})
	}
	sort.Slice(samples, func(i, j int) bool {
		return samples[i].RunAt.Before(samples[j].RunAt)
	})
	return samples, nil
}

func populateClients(summary *SiteSummary, clients []clientWireEntry) {
	bandAgg := make(map[string]*WifiBandClientSummary)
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
					agg = &WifiBandClientSummary{Band: band}
					bandAgg[band] = agg
				}
				agg.ActiveClients++
				if sta.Signal != nil && *sta.Signal < 0 {
					if *sta.Signal <= weakSignalThresholdDBM {
						agg.WeakSignalClients++
					}
					if agg.MinSignalDBM == nil || *sta.Signal < *agg.MinSignalDBM {
						v := *sta.Signal
						agg.MinSignalDBM = &v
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
			downBytes = firstUint64(sta.TxBytes, sta.WiredTxBytes)
			upBytes = firstUint64(sta.RxBytes, sta.WiredRxBytes)
		} else {
			downBytes = sta.TxBytes
			upBytes = sta.RxBytes
		}

		entry := NetworkClientTelemetry{
			MAC:           mac,
			Name:          resolveClientName(sta, mac),
			IsWired:       sta.IsWired,
			UptimeSeconds: nonNegativeFloat(sta.Uptime),
			DownloadBytes: downBytes,
			UploadBytes:   upBytes,
			Anomalies:     sta.Anomalies,
		}
		if sta.IsWired {
			entry.SwitchPort = positiveUint32(sta.SwPort)
			entry.WiredSpeedMegabits = positiveFloat(sta.WiredRateMbps)
		} else {
			entry.Band = normalizeBand(sta.Radio)
			entry.SSID = strings.TrimSpace(sta.ESSID)
			entry.SignalDBM = sanitizeSignal(sta.Signal)
			entry.SNRDB = positiveFloat(sta.RSSI)
			entry.TxRateMegabits = kbpsToMbps(sta.TxRateKbps)
			entry.RxRateMegabits = kbpsToMbps(sta.RxRateKbps)
			entry.TxRetriesPercent = nonNegativeFloat(sta.WifiTxRetriesPercent)
			entry.TxRetries = sta.TxRetries
			entry.TxAttempts = sta.WifiTxAttempts
			entry.NSS = parseMIMOStreams(sta.MIMO, sta.NSS)
			entry.TxMCS = firstUint32(sta.TxMCSIndex, sta.TxMCS)
			entry.ChannelWidthMegahertz = positiveUint32(sta.ChannelWidth)
			entry.SatisfactionPercent = sanitizeSatisfaction(firstFloat(sta.WifiExperienceScore, sta.Satisfaction))
		}
		parsed = append(parsed, entry)
	}

	// Disambiguate any duplicate display names (e.g. on v1 fallback) with the last 2 MAC octets.
	nameCounts := make(map[string]int, len(parsed))
	for _, c := range parsed {
		nameCounts[c.Name]++
	}
	for i := range parsed {
		if nameCounts[parsed[i].Name] > 1 {
			if suffix := shortMACSuffix(parsed[i].MAC); suffix != "" && !strings.HasSuffix(strings.ToLower(parsed[i].Name), suffix) {
				parsed[i].Name = parsed[i].Name + " " + suffix
			}
		}
	}

	sort.Slice(parsed, func(i, j int) bool {
		return parsed[i].MAC < parsed[j].MAC
	})
	summary.Clients = parsed

	bands := make([]string, 0, len(bandAgg))
	for band := range bandAgg {
		bands = append(bands, band)
	}
	sort.Strings(bands)
	for _, band := range bands {
		summary.WifiBandSummaries = append(summary.WifiBandSummaries, *bandAgg[band])
	}
}

func resolveClientName(sta clientWireEntry, mac string) string {
	for _, candidate := range []string{sta.DisplayName, sta.Name, sta.Hostname, sta.OUI} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return mac
}

func shortMACSuffix(mac string) string {
	parts := strings.Split(mac, ":")
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-2] + ":" + parts[len(parts)-1]
}

// fetchSettledWanTrafficBucket reads the latest UTC-aligned 5-minute WAN traffic bucket per client
// once it has settled (after wanBucketSettleSeconds), caching the completed bucket for 5 minutes.
// Application and category fields are discarded during JSON decoding.
func (c *Client) fetchSettledWanTrafficBucket(
	ctx context.Context,
	v2SitePath string,
	activeClients []NetworkClientTelemetry,
	now time.Time,
) *ClientWanTrafficBucket {
	settledUnix := now.Unix() - wanBucketSettleSeconds
	if settledUnix < wanBucketSeconds {
		return nil
	}
	bucketEndSec := (settledUnix / wanBucketSeconds) * wanBucketSeconds
	bucketStartSec := bucketEndSec - wanBucketSeconds

	c.wanBucketMu.Lock()
	cached := c.wanBucket
	c.wanBucketMu.Unlock()

	if cached != nil && cached.BucketEnd.Unix() == bucketEndSec {
		return cached
	}

	path := fmt.Sprintf("%s/traffic?start=%d&end=%d&includeUnidentified=true",
		v2SitePath, bucketStartSec*1000, bucketEndSec*1000)
	var resp trafficResponseWire
	if err := c.getJSON(ctx, path, &resp); err != nil {
		if cached != nil && now.Sub(cached.BucketEnd) <= wanBucketMaxAge {
			return cached
		}
		return nil
	}

	byMAC := make(map[string]*ClientWanTrafficEntry, len(activeClients)+len(resp.ClientUsageByApp))
	// Seed active clients at 0 so idle 5-minute buckets explicitly drop to zero.
	for _, cli := range activeClients {
		if cli.MAC == "" {
			continue
		}
		byMAC[cli.MAC] = &ClientWanTrafficEntry{
			MAC:     cli.MAC,
			Name:    cli.Name,
			IsWired: cli.IsWired,
		}
	}

	for _, item := range resp.ClientUsageByApp {
		mac := strings.ToLower(strings.TrimSpace(item.Client.MAC))
		if mac == "" {
			continue
		}
		var down, up uint64
		for _, usage := range item.UsageByApp {
			down += usage.BytesReceived
			up += usage.BytesTransmitted
		}
		entry, exists := byMAC[mac]
		if !exists {
			name := resolveClientName(clientWireEntry{
				Name:     item.Client.Name,
				Hostname: item.Client.Hostname,
				OUI:      item.Client.OUI,
			}, mac)
			entry = &ClientWanTrafficEntry{
				MAC:     mac,
				Name:    name,
				IsWired: item.Client.IsWired,
			}
			byMAC[mac] = entry
		}
		entry.DownloadBytes += down
		entry.UploadBytes += up
	}

	entries := make([]ClientWanTrafficEntry, 0, len(byMAC))
	for _, entry := range byMAC {
		entries = append(entries, *entry)
	}
	nameCounts := make(map[string]int, len(entries))
	for _, e := range entries {
		nameCounts[e.Name]++
	}
	for i := range entries {
		if nameCounts[entries[i].Name] > 1 {
			if suffix := shortMACSuffix(entries[i].MAC); suffix != "" && !strings.HasSuffix(strings.ToLower(entries[i].Name), suffix) {
				entries[i].Name = entries[i].Name + " " + suffix
			}
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].MAC < entries[j].MAC
	})

	bucket := &ClientWanTrafficBucket{
		BucketStart: time.Unix(bucketStartSec, 0).UTC(),
		BucketEnd:   time.Unix(bucketEndSec, 0).UTC(),
		Clients:     entries,
	}
	c.wanBucketMu.Lock()
	c.wanBucket = bucket
	c.wanBucketMu.Unlock()
	return bucket
}

func populateDevicesAndInterfaces(
	summary *SiteSummary,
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

	dhcpByName := make(map[string]struct{ active, max *uint64 })
	for _, entry := range enrichedLAN {
		name := strings.TrimSpace(entry.Configuration.Name)
		if name == "" {
			name = strings.TrimSpace(entry.Name)
		}
		if name == "" {
			continue
		}
		active := firstUint64(entry.Statistics.DHCPActiveLeases, entry.Details.DHCPActiveLeases, entry.DHCPActiveLeases)
		maxLeases := firstUint64(entry.Statistics.DHCPMaxLeases, entry.Details.DHCPMaxLeases, entry.DHCPMaxLeases)
		dhcpByName[name] = struct{ active, max *uint64 }{active: active, max: maxLeases}
	}

	seenSubnets := make(map[string]struct{})

	for _, dev := range devices {
		devName := strings.TrimSpace(dev.Name)
		if devName == "" {
			devName = dev.Model
		}

		temps := extractTemperatures(dev)
		summary.Devices = append(summary.Devices, NetworkDevice{
			Name:                devName,
			Model:               dev.Model,
			DeviceType:          dev.Type,
			Version:             dev.Version,
			Online:              dev.State == 1,
			UptimeSeconds:       dev.Uptime,
			CPUPercent:          parseFloatString(dev.SystemStats.CPU),
			MemoryPercent:       parseFloatString(dev.SystemStats.Mem),
			LoadAverage1m:       parseFloatString(dev.SysStats.LoadAvg1),
			LoadAverage5m:       parseFloatString(dev.SysStats.LoadAvg5),
			LoadAverage15m:      parseFloatString(dev.SysStats.LoadAvg15),
			Temperatures:        temps,
			ActiveClients:       dev.NumSta,
			SatisfactionPercent: sanitizeSatisfaction(dev.Satisfaction),
		})

		// LAN switch ports (exclude uplink/WAN ports to stay strictly orthogonal).
		for _, port := range dev.PortTable {
			isWAN := port.IsUplink || strings.EqualFold(port.NetworkName, "wan")
			if isWAN {
				continue
			}
			summary.LanPorts = append(summary.LanPorts, SwitchPortTelemetry{
				DeviceName:             devName,
				PortIndex:              port.PortIdx,
				Name:                   port.Name,
				InterfaceName:          port.IfName,
				IsUplink:               false,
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
			summary.LanSubnets = append(summary.LanSubnets, SubnetTelemetry{
				Name:             name,
				InterfaceName:    netw.DomainName,
				Up:               netw.Up,
				DHCPLeasesActive: active,
				DHCPLeasesMax:    maxLeases,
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
			summary.WifiRadios = append(summary.WifiRadios, WifiRadioTelemetry{
				DeviceName:                            devName,
				Band:                                  band,
				Channel:                               channel,
				ChannelWidthMegahertz:                 width,
				TxPowerDBM:                            txPower,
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
			summary.WifiVaps = append(summary.WifiVaps, WifiVapTelemetry{
				DeviceName:          devName,
				Band:                band,
				SSID:                ssid,
				Up:                  vap.Up || strings.EqualFold(vap.State, "RUN"),
				RxBytes:             vap.RxBytes,
				TxBytes:             vap.TxBytes,
				TxAttempts:          vap.WifiTxAttempts,
				TxRetries:           vap.TxRetries,
				TxDropped:           vap.WifiTxDropped,
				RxDropped:           vap.RxDropped,
				ActiveClients:       vap.NumSta,
				AvgClientSignalDBM:  sanitizeSignal(vap.AvgClientSignal),
				SatisfactionPercent: sanitizeSatisfaction(vap.Satisfaction),
			})
		}

		// WAN gateway telemetry (take primary gateway device that reports wan1 or uplink).
		if summary.Wan == nil && (dev.WAN1 != nil || dev.Uplink != nil) {
			wan := &WanTelemetry{DeviceName: devName}
			if dev.WAN1 != nil {
				wan.Up = dev.WAN1.Up
				wan.LinkSpeedMegabitsPerSecond = dev.WAN1.Speed
				wan.RxBytes = dev.WAN1.RxBytes
				wan.TxBytes = dev.WAN1.TxBytes
				wan.RxErrors = dev.WAN1.RxErrors
				wan.TxErrors = dev.WAN1.TxErrors
			}
			if dev.Uplink != nil {
				if dev.WAN1 == nil {
					wan.Up = dev.Uplink.Up
					wan.LinkSpeedMegabitsPerSecond = dev.Uplink.Speed
					wan.RxBytes = dev.Uplink.RxBytes
					wan.TxBytes = dev.Uplink.TxBytes
					wan.RxErrors = dev.Uplink.RxErrors
					wan.TxErrors = dev.Uplink.TxErrors
				}
				wan.UptimeSeconds = dev.Uplink.Uptime
			}
			if wanHealth != nil {
				wan.ISPName = wanHealth.ISPName
				wan.ASN = wanHealth.ASN
				if wanHealth.UptimeStats.WAN != nil && wanHealth.UptimeStats.WAN.Uptime != nil {
					wan.UptimeSeconds = wanHealth.UptimeStats.WAN.Uptime
				} else if wan.UptimeSeconds == nil && wanHealth.Uptime != nil {
					wan.UptimeSeconds = wanHealth.Uptime
				}
			}
			if wan.UptimeSeconds == nil && wwwHealth != nil && wwwHealth.Uptime != nil {
				wan.UptimeSeconds = wwwHealth.Uptime
			}
			if dev.SpeedtestStatus != nil && dev.SpeedtestStatus.RunDate > 0 &&
				dev.SpeedtestStatus.XputDownload != nil && dev.SpeedtestStatus.XputUpload != nil {
				lat := 0.0
				if dev.SpeedtestStatus.Latency != nil {
					lat = *dev.SpeedtestStatus.Latency
				}
				wan.LatestSpeedtest = &WanSpeedtestSample{
					RunAt:                  normalizeTimestamp(dev.SpeedtestStatus.RunDate),
					DownloadMegabitsPerSec: *dev.SpeedtestStatus.XputDownload,
					UploadMegabitsPerSec:   *dev.SpeedtestStatus.XputUpload,
					LatencyMilliseconds:    lat,
					ServerCity:             dev.SpeedtestStatus.Server.City,
					ServerCountry:          dev.SpeedtestStatus.Server.Country,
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
		summary.LanSubnets = append(summary.LanSubnets, SubnetTelemetry{
			Name:             name,
			Up:               true,
			DHCPLeasesActive: enriched.active,
			DHCPLeasesMax:    enriched.max,
		})
	}
	sort.Slice(summary.LanSubnets, func(i, j int) bool {
		return summary.LanSubnets[i].Name < summary.LanSubnets[j].Name
	})
}

func extractTemperatures(dev deviceWireEntry) []DeviceTemperature {
	seen := make(map[string]struct{})
	out := make([]DeviceTemperature, 0, len(dev.Temperatures))
	for _, t := range dev.Temperatures {
		if t.Value == nil || math.IsNaN(*t.Value) || math.IsInf(*t.Value, 0) {
			continue
		}
		sensor := normalizeSensorName(t.Name)
		if _, exists := seen[sensor]; exists {
			continue
		}
		seen[sensor] = struct{}{}
		out = append(out, DeviceTemperature{
			Sensor:  sensor,
			Celsius: *t.Value,
		})
	}
	if len(out) == 0 && dev.GeneralTemperature != nil {
		out = append(out, DeviceTemperature{
			Sensor:  "general",
			Celsius: *dev.GeneralTemperature,
		})
	}
	return out
}

func sanitizeSatisfaction(v *float64) *float64 {
	if v == nil || *v < 0 {
		return nil
	}
	return v
}

func sanitizeSignal(v *float64) *float64 {
	if v == nil || *v >= 0 {
		return nil
	}
	return v
}

func firstFloat(vals ...*float64) *float64 {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

func firstUint64(vals ...*uint64) *uint64 {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

func (c *Client) readAPIKey() (string, error) {
	raw, err := os.ReadFile(c.apiKeyFile)
	if err != nil {
		return "", fmt.Errorf("read unifi api key file: %w", err)
	}
	key := strings.TrimSpace(string(raw))
	if key == "" {
		return "", fmt.Errorf("unifi api key file is empty")
	}
	return key, nil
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

func (c *Client) fetchBytes(ctx context.Context, path string) ([]byte, error) {
	if c.credentialsFile != "" {
		return c.fetchBytesSession(ctx, path)
	}
	apiKey, err := c.readAPIKey()
	if err != nil {
		return nil, err
	}
	return c.doGET(ctx, path, apiKey, "")
}

func (c *Client) fetchBytesSession(ctx context.Context, path string) ([]byte, error) {
	csrf, err := c.ensureSession(ctx, false)
	if err != nil {
		return nil, err
	}
	body, err := c.doGET(ctx, path, "", csrf)
	if err == nil {
		return body, nil
	}
	var statusErr *httpStatusError
	if errors.As(err, &statusErr) && statusErr.statusCode == http.StatusUnauthorized {
		csrf, loginErr := c.ensureSession(ctx, true)
		if loginErr != nil {
			return nil, loginErr
		}
		return c.doGET(ctx, path, "", csrf)
	}
	return nil, err
}

func (c *Client) doGET(ctx context.Context, path, apiKey, csrfToken string) ([]byte, error) {
	endpoint := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build unifi request %s: %w", path, err)
	}
	if apiKey != "" {
		req.Header.Set("X-API-KEY", apiKey)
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
	body, err := c.fetchBytes(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode unifi %s: %w", path, err)
	}
	return nil
}
