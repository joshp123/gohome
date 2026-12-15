package unifi

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// SwitchPortTelemetry holds verified hardware switch port status and byte/error counters.
// Note: UniFi Dream Machine switch drivers swap rx_packets/tx_packets on all ports,
// so packet counters are intentionally excluded.
type SwitchPortTelemetry struct {
	DeviceName             string
	PortIndex              uint32
	Name                   string
	InterfaceName          string
	IsUplink               bool
	Up                     bool
	SpeedMegabitsPerSecond *float64
	FullDuplex             bool
	RxBytes                *uint64
	TxBytes                *uint64
	RxDropped              *uint64
	TxDropped              *uint64
	RxErrors               *uint64
	TxErrors               *uint64
}

// SubnetTelemetry holds DHCP pool and interface state for one local LAN subnet.
type SubnetTelemetry struct {
	Name             string
	InterfaceName    string
	Up               bool
	DHCPLeasesActive *uint64
	DHCPLeasesMax    *uint64
}

// WifiRadioTelemetry holds per-band RF channel, airtime utilization, and retry metrics.
type WifiRadioTelemetry struct {
	DeviceName                            string
	Band                                  string
	Channel                               *uint32
	ChannelWidthMegahertz                 *uint32
	TxPowerDBM                            *float64
	ChannelUtilizationTotalPercent        *float64
	ChannelUtilizationSelfTxPercent       *float64
	ChannelUtilizationSelfRxPercent       *float64
	ChannelUtilizationInterferencePercent *float64
	TxRetriesPercent                      *float64
	ActiveClients                         *uint64
}

// WifiVapTelemetry holds per-SSID/band monotonic traffic and RF quality counters.
type WifiVapTelemetry struct {
	DeviceName          string
	Band                string
	SSID                string
	Up                  bool
	RxBytes             *uint64
	TxBytes             *uint64
	TxAttempts          *uint64
	TxRetries           *uint64
	TxDropped           *uint64
	RxDropped           *uint64
	ActiveClients       *uint64
	AvgClientSignalDBM  *float64
	SatisfactionPercent *float64
}

// WifiBandClientSummary holds anonymous aggregate wireless client RF health per band.
type WifiBandClientSummary struct {
	Band              string
	ActiveClients     uint64
	WeakSignalClients uint64
	MinSignalDBM      *float64
	Anomalies         uint64
}

// NetworkClientTelemetry holds per-device RF, link health, and aggregate byte counters.
// DownloadBytes and UploadBytes are normalized to the client's perspective:
// UniFi's controller tx_bytes = router->client (client download),
// UniFi's controller rx_bytes = client->router (client upload).
// No sites, domains, destinations, DNS queries, or DPI categories are ever collected.
type NetworkClientTelemetry struct {
	MAC                    string
	Name                   string
	IsWired                bool
	SwitchPort             *uint32
	Band                   string
	SSID                   string
	UptimeSeconds          *float64
	DownloadBytes          *uint64
	UploadBytes            *uint64
	WiredSpeedMegabits     *float64
	SignalDBM              *float64
	SNRDB                  *float64
	TxRateMegabits         *float64
	RxRateMegabits         *float64
	TxRetriesPercent       *float64
	TxRetries              *uint64
	TxAttempts             *uint64
	NSS                    *uint32
	TxMCS                  *uint32
	ChannelWidthMegahertz  *uint32
	SatisfactionPercent    *float64
	Anomalies              *uint64
}

// ClientWanTrafficEntry holds one device's total WAN (internet) bytes for one settled 5-minute window.
type ClientWanTrafficEntry struct {
	MAC           string
	Name          string
	IsWired       bool
	DownloadBytes uint64
	UploadBytes   uint64
}

// ClientWanTrafficBucket holds one settled 5-minute UTC-aligned interval of per-device WAN bytes.
type ClientWanTrafficBucket struct {
	BucketStart time.Time
	BucketEnd   time.Time
	Clients     []ClientWanTrafficEntry
}

// WanSpeedtestSample holds one WAN speedtest measurement reported by the controller.
type WanSpeedtestSample struct {
	RunAt                    time.Time
	DownloadMegabitsPerSec   float64
	UploadMegabitsPerSec     float64
	LatencyMilliseconds      float64
	ServerCity               string
	ServerCountry            string
}

// WanTelemetry holds orthogonal WAN physical link, monotonic traffic, uptime, and speedtest stats.
type WanTelemetry struct {
	DeviceName                 string
	Up                         bool
	LinkSpeedMegabitsPerSecond *float64
	RxBytes                    *uint64
	TxBytes                    *uint64
	RxErrors                   *uint64
	TxErrors                   *uint64
	UptimeSeconds              *float64
	ISPName                    string
	ASN                        *uint64
	LatestSpeedtest            *WanSpeedtestSample
}

// DeviceTemperature holds one named hardware thermal sensor reading.
type DeviceTemperature struct {
	Sensor  string
	Celsius float64
}

// NetworkDevice holds hardware health telemetry for one adopted UniFi gateway, switch, or AP.
type NetworkDevice struct {
	Name                string
	Model               string
	DeviceType          string
	Version             string
	Online              bool
	UptimeSeconds       *float64
	CPUPercent          *float64
	MemoryPercent       *float64
	LoadAverage1m       *float64
	LoadAverage5m       *float64
	LoadAverage15m      *float64
	Temperatures        []DeviceTemperature
	ActiveClients       *uint64
	SatisfactionPercent *float64
}

// SiteSummary aggregates one read of UniFi OS + UniFi Network orthogonal telemetry.
type SiteSummary struct {
	ControllerName    string
	HardwareShortname string
	Site              string
	WiredClients      uint64
	WirelessClients   uint64
	LanPorts          []SwitchPortTelemetry
	LanSubnets        []SubnetTelemetry
	WifiRadios        []WifiRadioTelemetry
	WifiVaps          []WifiVapTelemetry
	WifiBandSummaries []WifiBandClientSummary
	Clients           []NetworkClientTelemetry
	WanTrafficBucket  *ClientWanTrafficBucket
	Wan               *WanTelemetry
	Devices           []NetworkDevice
	ObservedAt        time.Time
}

type systemResponse struct {
	Name     string `json:"name"`
	Hardware struct {
		Shortname string `json:"shortname"`
	} `json:"hardware"`
}

type healthEnvelope struct {
	Data []healthWireEntry `json:"data"`
}

type healthWireEntry struct {
	Subsystem   string   `json:"subsystem"`
	Status      string   `json:"status"`
	Uptime      *float64 `json:"uptime"`
	ISPName     string   `json:"isp_name"`
	ASN         *uint64  `json:"asn"`
	UptimeStats struct {
		WAN *struct {
			Uptime *float64 `json:"uptime"`
		} `json:"WAN"`
	} `json:"uptime_stats"`
}

type deviceEnvelope struct {
	Data []deviceWireEntry `json:"data"`
}

type deviceWireEntry struct {
	Name               string               `json:"name"`
	Model              string               `json:"model"`
	Type               string               `json:"type"`
	Version            string               `json:"version"`
	State              int                  `json:"state"`
	Uptime             *float64             `json:"uptime"`
	NumSta             *uint64              `json:"num_sta"`
	Satisfaction       *float64             `json:"satisfaction"`
	GeneralTemperature *float64             `json:"general_temperature"`
	Temperatures       []deviceTempWire     `json:"temperatures"`
	SystemStats        struct {
		CPU string `json:"cpu"`
		Mem string `json:"mem"`
	} `json:"system-stats"`
	SysStats struct {
		LoadAvg1  string `json:"loadavg_1"`
		LoadAvg5  string `json:"loadavg_5"`
		LoadAvg15 string `json:"loadavg_15"`
	} `json:"sys_stats"`
	PortTable       []portWireEntry       `json:"port_table"`
	NetworkTable    []networkWireEntry    `json:"network_table"`
	RadioTable      []radioWireEntry      `json:"radio_table"`
	RadioTableStats []radioStatsWireEntry `json:"radio_table_stats"`
	VapTable        []vapWireEntry        `json:"vap_table"`
	WAN1            *portWireEntry        `json:"wan1"`
	Uplink          *uplinkWireEntry      `json:"uplink"`
	SpeedtestStatus *speedtestStatusWire  `json:"speedtest-status"`
}

type deviceTempWire struct {
	Name  string   `json:"name"`
	Type  string   `json:"type"`
	Value *float64 `json:"value"`
}

type portWireEntry struct {
	PortIdx     uint32   `json:"port_idx"`
	Name        string   `json:"name"`
	IfName      string   `json:"ifname"`
	NetworkName string   `json:"network_name"`
	IsUplink    bool     `json:"is_uplink"`
	Up          bool     `json:"up"`
	Speed       *float64 `json:"speed"`
	FullDuplex  bool     `json:"full_duplex"`
	RxBytes     *uint64  `json:"rx_bytes"`
	TxBytes     *uint64  `json:"tx_bytes"`
	RxDropped   *uint64  `json:"rx_dropped"`
	TxDropped   *uint64  `json:"tx_dropped"`
	RxErrors    *uint64  `json:"rx_errors"`
	TxErrors    *uint64  `json:"tx_errors"`
}

type uplinkWireEntry struct {
	Up        bool     `json:"up"`
	Speed     *float64 `json:"speed"`
	RxBytes   *uint64  `json:"rx_bytes"`
	TxBytes   *uint64  `json:"tx_bytes"`
	RxErrors  *uint64  `json:"rx_errors"`
	TxErrors  *uint64  `json:"tx_errors"`
	Uptime    *float64 `json:"uptime"`
}

type networkWireEntry struct {
	Name                 string  `json:"name"`
	DomainName           string  `json:"domain_name"`
	IfName               string  `json:"ip"`
	Up                   bool    `json:"up"`
	ActiveDHCPLeaseCount *uint64 `json:"active_dhcp_lease_count"`
}

type radioWireEntry struct {
	Name    string          `json:"name"`
	Radio   string          `json:"radio"`
	Channel json.RawMessage `json:"channel"`
	HT      json.RawMessage `json:"ht"`
	TxPower json.RawMessage `json:"tx_power"`
}

type radioStatsWireEntry struct {
	Name         string   `json:"name"`
	Radio        string   `json:"radio"`
	Channel      *uint32  `json:"channel"`
	TxPower      *float64 `json:"tx_power"`
	CuTotal      *float64 `json:"cu_total"`
	CuSelfRx     *float64 `json:"cu_self_rx"`
	CuSelfTx     *float64 `json:"cu_self_tx"`
	CuInterf     *float64 `json:"cu_interf"`
	TxRetriesPct *float64 `json:"tx_retries_pct"`
	NumSta       *uint64  `json:"num_sta"`
}

type vapWireEntry struct {
	Name            string   `json:"name"`
	Radio           string   `json:"radio"`
	ESSID           string   `json:"essid"`
	Up              bool     `json:"up"`
	State           string   `json:"state"`
	RxBytes         *uint64  `json:"rx_bytes"`
	TxBytes         *uint64  `json:"tx_bytes"`
	WifiTxAttempts  *uint64  `json:"wifi_tx_attempts"`
	TxRetries       *uint64  `json:"tx_retries"`
	WifiTxDropped   *uint64  `json:"wifi_tx_dropped"`
	RxDropped       *uint64  `json:"rx_dropped"`
	NumSta          *uint64  `json:"num_sta"`
	AvgClientSignal *float64 `json:"avg_client_signal"`
	Satisfaction    *float64 `json:"satisfaction"`
}

type speedtestStatusWire struct {
	RunDate      int64    `json:"rundate"`
	Latency      *float64 `json:"latency"`
	XputDownload *float64 `json:"xput_download"`
	XputUpload   *float64 `json:"xput_upload"`
	Server       struct {
		City    string `json:"city"`
		Country string `json:"country"`
	} `json:"server"`
}

type speedtestHistoryWire struct {
	Time         int64    `json:"time"`
	DownloadMbps *float64 `json:"download_mbps"`
	UploadMbps   *float64 `json:"upload_mbps"`
	LatencyMs    *float64 `json:"latency_ms"`
	City         string   `json:"city"`
	Country      string   `json:"country"`
	// Alternate field names seen in some UniFi Network versions.
	XputDownload *float64 `json:"xput_download"`
	XputUpload   *float64 `json:"xput_upload"`
	Latency      *float64 `json:"latency"`
}

type lanEnrichedWire struct {
	Configuration struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	} `json:"configuration"`
	Statistics struct {
		DHCPActiveLeases *uint64 `json:"dhcp_active_leases"`
		DHCPMaxLeases    *uint64 `json:"dhcp_max_leases"`
	} `json:"statistics"`
	Details struct {
		DHCPActiveLeases *uint64 `json:"dhcp_active_leases"`
		DHCPMaxLeases    *uint64 `json:"dhcp_max_leases"`
	} `json:"details"`
	// Flat fallback fields in case Network returns them at top-level.
	Name             string  `json:"name"`
	DHCPActiveLeases *uint64 `json:"dhcp_active_leases"`
	DHCPMaxLeases    *uint64 `json:"dhcp_max_leases"`
}

type clientEnvelope struct {
	Data []clientWireEntry `json:"data"`
}

// clientWireEntry decodes both UniFi Network v2 (/clients/active) and v1 (/stat/sta) client payloads.
type clientWireEntry struct {
	MAC                   string   `json:"mac"`
	DisplayName           string   `json:"display_name"`
	Name                  string   `json:"name"`
	Hostname              string   `json:"hostname"`
	OUI                   string   `json:"oui"`
	IsWired               bool     `json:"is_wired"`
	SwPort                *uint32  `json:"sw_port"`
	WiredRateMbps         *float64 `json:"wired_rate_mbps"`
	Radio                 string   `json:"radio"`
	ESSID                 string   `json:"essid"`
	Signal                *float64 `json:"signal"`
	RSSI                  *float64 `json:"rssi"`
	TxRateKbps            *float64 `json:"tx_rate"`
	RxRateKbps            *float64 `json:"rx_rate"`
	WifiTxRetriesPercent  *float64 `json:"wifi_tx_retries_percentage"`
	TxRetries             *uint64  `json:"tx_retries"`
	WifiTxAttempts        *uint64  `json:"wifi_tx_attempts"`
	MIMO                  string   `json:"mimo"`
	NSS                   *uint32  `json:"nss"`
	TxMCSIndex            *uint32  `json:"tx_mcs_index"`
	TxMCS                 *uint32  `json:"tx_mcs"`
	ChannelWidth          *uint32  `json:"channel_width"`
	WifiExperienceScore   *float64 `json:"wifi_experience_score"`
	Satisfaction          *float64 `json:"satisfaction"`
	Anomalies             *uint64  `json:"anomalies"`
	Uptime                *float64 `json:"uptime"`
	RxBytes               *uint64  `json:"rx_bytes"`
	TxBytes               *uint64  `json:"tx_bytes"`
	WiredRxBytes          *uint64  `json:"wired-rx_bytes"`
	WiredTxBytes          *uint64  `json:"wired-tx_bytes"`
}

// trafficResponseWire decodes only client identity and aggregate byte counts from UniFi v2 traffic.
// Application, category, and destination fields are intentionally absent so encoding/json discards them.
type trafficResponseWire struct {
	ClientUsageByApp []struct {
		Client struct {
			MAC      string `json:"mac"`
			Name     string `json:"name"`
			Hostname string `json:"hostname"`
			OUI      string `json:"oui"`
			IsWired  bool   `json:"is_wired"`
		} `json:"client"`
		UsageByApp []struct {
			BytesReceived    uint64 `json:"bytes_received"`
			BytesTransmitted uint64 `json:"bytes_transmitted"`
		} `json:"usage_by_app"`
	} `json:"client_usage_by_app"`
}

func parseMIMOStreams(mimo string, fallback *uint32) *uint32 {
	trimmed := strings.TrimSpace(strings.ToUpper(mimo))
	if after, ok := strings.CutPrefix(trimmed, "MIMO_"); ok {
		if n, err := strconv.ParseUint(after, 10, 32); err == nil && n > 0 {
			v := uint32(n)
			return &v
		}
	}
	if fallback != nil && *fallback > 0 {
		v := *fallback
		return &v
	}
	return nil
}

func kbpsToMbps(v *float64) *float64 {
	if v == nil || *v <= 0 || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	mbps := *v / 1000.0
	return &mbps
}

func positiveFloat(v *float64) *float64 {
	if v == nil || *v <= 0 || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	val := *v
	return &val
}

func nonNegativeFloat(v *float64) *float64 {
	if v == nil || *v < 0 || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	val := *v
	return &val
}

func positiveUint32(v *uint32) *uint32 {
	if v == nil || *v == 0 {
		return nil
	}
	val := *v
	return &val
}

func firstUint32(vals ...*uint32) *uint32 {
	for _, v := range vals {
		if v != nil {
			val := *v
			return &val
		}
	}
	return nil
}

func normalizeBand(radio string) string {
	switch strings.ToLower(strings.TrimSpace(radio)) {
	case "ng", "2g", "2.4g", "2.4ghz":
		return "2.4ghz"
	case "na", "5g", "5ghz":
		return "5ghz"
	case "6e", "6g", "6ghz":
		return "6ghz"
	default:
		return strings.ToLower(strings.TrimSpace(radio))
	}
}

func normalizeSensorName(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	trimmed = strings.ReplaceAll(trimmed, " ", "_")
	if trimmed == "" {
		return "general"
	}
	return trimmed
}

func parseFloatString(raw string) *float64 {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

func parseUint32Raw(raw json.RawMessage) *uint32 {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	trimmed = strings.Trim(trimmed, "\"")
	v, err := strconv.ParseUint(trimmed, 10, 32)
	if err != nil {
		return nil
	}
	u := uint32(v)
	return &u
}

func parseFloatRaw(raw json.RawMessage) *float64 {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	trimmed = strings.Trim(trimmed, "\"")
	return parseFloatString(trimmed)
}

func normalizeTimestamp(ts int64) time.Time {
	if ts <= 0 {
		return time.Time{}
	}
	// UniFi mixes second epochs (~1.7e9) and millisecond epochs (~1.7e12).
	if ts > 1_000_000_000_000 {
		return time.UnixMilli(ts).UTC()
	}
	return time.Unix(ts, 0).UTC()
}
