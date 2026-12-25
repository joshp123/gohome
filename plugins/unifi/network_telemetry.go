package unifi

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// NetworkClientTelemetry holds per-device RF, link health, and aggregate byte counters.
// DownloadBytes and UploadBytes are normalized to the client's perspective:
// UniFi's controller tx_bytes = router->client (client download),
// UniFi's controller rx_bytes = client->router (client upload).
// No sites, domains, destinations, DNS queries, or DPI categories are ever collected.
type NetworkClientTelemetry struct {
	MAC                   string
	Name                  string
	IsWired               bool
	SwitchPort            *uint32
	Band                  string
	SSID                  string
	UptimeSeconds         *float64
	DownloadBytes         *uint64
	UploadBytes           *uint64
	WiredSpeedMegabits    *float64
	SignalDBM             *float64
	SNRDB                 *float64
	TxRateMegabits        *float64
	RxRateMegabits        *float64
	TxRetriesPercent      *float64
	TxRetries             *uint64
	TxAttempts            *uint64
	NSS                   *uint32
	TxMCS                 *uint32
	ChannelWidthMegahertz *uint32
	SatisfactionPercent   *float64
	Anomalies             *uint64
}

func (c NetworkClientTelemetry) connection() string {
	if c.IsWired {
		return "wired"
	}
	return "wifi"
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
	MAC                string           `json:"mac"`
	Name               string           `json:"name"`
	Model              string           `json:"model"`
	Type               string           `json:"type"`
	Version            string           `json:"version"`
	State              int              `json:"state"`
	Uptime             *float64         `json:"uptime"`
	NumSta             *uint64          `json:"num_sta"`
	Satisfaction       *float64         `json:"satisfaction"`
	GeneralTemperature *float64         `json:"general_temperature"`
	Temperatures       []deviceTempWire `json:"temperatures"`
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
	Uptime *float64 `json:"uptime"`
}

type networkWireEntry struct {
	Name                 string  `json:"name"`
	Up                   bool    `json:"up"`
	ActiveDHCPLeaseCount *uint64 `json:"active_dhcp_lease_count"`
}

type radioWireEntry struct {
	Name    string          `json:"name"`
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
	MAC                  string   `json:"mac"`
	DisplayName          string   `json:"display_name"`
	Name                 string   `json:"name"`
	Hostname             string   `json:"hostname"`
	OUI                  string   `json:"oui"`
	IsWired              bool     `json:"is_wired"`
	SwPort               *uint32  `json:"sw_port"`
	WiredRateMbps        *float64 `json:"wired_rate_mbps"`
	Radio                string   `json:"radio"`
	ESSID                string   `json:"essid"`
	Signal               *float64 `json:"signal"`
	RSSI                 *float64 `json:"rssi"`
	TxRateKbps           *float64 `json:"tx_rate"`
	RxRateKbps           *float64 `json:"rx_rate"`
	WifiTxRetriesPercent *float64 `json:"wifi_tx_retries_percentage"`
	TxRetries            *uint64  `json:"tx_retries"`
	WifiTxAttempts       *uint64  `json:"wifi_tx_attempts"`
	MIMO                 string   `json:"mimo"`
	NSS                  *uint32  `json:"nss"`
	TxMCSIndex           *uint32  `json:"tx_mcs_index"`
	TxMCS                *uint32  `json:"tx_mcs"`
	ChannelWidth         *uint32  `json:"channel_width"`
	WifiExperienceScore  *float64 `json:"wifi_experience_score"`
	Satisfaction         *float64 `json:"satisfaction"`
	Anomalies            *uint64  `json:"anomalies"`
	Uptime               *float64 `json:"uptime"`
	RxBytes              *uint64  `json:"rx_bytes"`
	TxBytes              *uint64  `json:"tx_bytes"`
	WiredRxBytes         *uint64  `json:"wired-rx_bytes"`
	WiredTxBytes         *uint64  `json:"wired-tx_bytes"`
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
	if digits, ok := strings.CutPrefix(strings.ToUpper(strings.TrimSpace(mimo)), "MIMO_"); ok {
		if streams, err := strconv.ParseUint(digits, 10, 32); err == nil && streams > 0 {
			value := uint32(streams)
			return &value
		}
	}
	return positive(fallback)
}

func kbpsToMbps(v *float64) *float64 {
	if positive(v) == nil {
		return nil
	}
	mbps := *v / 1000.0
	return &mbps
}

// positive drops the 0 or -1 that UniFi sends when it has no reading.
func positive[T float64 | uint32](v *T) *T {
	if v == nil || *v <= 0 {
		return nil
	}
	return v
}

func nonNegative(v *float64) *float64 {
	if v == nil || *v < 0 {
		return nil
	}
	return v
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
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

// UniFi sends some radio settings as numbers and others as text, such as "auto".
func parseUint32Raw(raw json.RawMessage) *uint32 {
	parsed, err := strconv.ParseUint(strings.Trim(string(raw), `"`), 10, 32)
	if err != nil {
		return nil
	}
	value := uint32(parsed)
	return &value
}

func parseFloatRaw(raw json.RawMessage) *float64 {
	return parseFloatString(strings.Trim(string(raw), `"`))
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
