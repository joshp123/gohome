package unifi

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/joshp123/gohome/internal/core"
	"github.com/prometheus/client_golang/prometheus"
)

func unifiDesc(name, help string, labels []string) *prometheus.Desc {
	return prometheus.NewDesc("gohome_unifi_"+name, help, labels, nil)
}

var (
	portLabels            = []string{"site", "device", "port"}
	radioLabels           = []string{"site", "device", "band"}
	vapLabels             = []string{"site", "device", "band", "ssid"}
	deviceLabels          = []string{"site", "device", "model", "type"}
	clientBaseLabels      = []string{"site", "mac", "client", "connection"}
	clientConnectedLabels = []string{"site", "mac", "client", "connection", "band", "ssid", "port"}
	clientWiredLabels     = []string{"site", "mac", "client", "port"}
	clientWifiLabels      = []string{"site", "mac", "client", "band", "ssid"}

	scrapeSuccessDesc = unifiDesc("scrape_success", "Last UniFi controller scrape success (1=ok, 0=error)", nil)
	lastSuccessDesc   = unifiDesc("last_success_timestamp_seconds", "Last successful UniFi controller read (epoch seconds)", nil)

	lanClientsDesc          = unifiDesc("lan_clients_active", "Active wired LAN clients connected to the UniFi site", []string{"site"})
	lanPortUpDesc           = unifiDesc("lan_port_up", "UniFi LAN switch port link state (1=up, 0=down)", portLabels)
	lanPortSpeedDesc        = unifiDesc("lan_port_speed_megabits_per_second", "UniFi LAN switch port negotiated link speed in megabits per second", portLabels)
	lanPortRxDesc           = unifiDesc("lan_port_rx_bytes_total", "Monotonic bytes received on a UniFi LAN switch port (hardware switch MIB)", portLabels)
	lanPortTxDesc           = unifiDesc("lan_port_tx_bytes_total", "Monotonic bytes transmitted on a UniFi LAN switch port (hardware switch MIB)", portLabels)
	lanPortRxDropDesc       = unifiDesc("lan_port_rx_dropped_total", "Monotonic received frames dropped on a UniFi LAN switch port", portLabels)
	lanPortTxDropDesc       = unifiDesc("lan_port_tx_dropped_total", "Monotonic transmitted frames dropped on a UniFi LAN switch port", portLabels)
	lanPortRxErrDesc        = unifiDesc("lan_port_rx_errors_total", "Monotonic receive errors on a UniFi LAN switch port", portLabels)
	lanPortTxErrDesc        = unifiDesc("lan_port_tx_errors_total", "Monotonic transmit errors on a UniFi LAN switch port", portLabels)
	lanDHCPActiveDesc       = unifiDesc("lan_dhcp_leases_active", "Active DHCP leases on a UniFi LAN subnet", []string{"site", "network"})
	lanDHCPMaxDesc          = unifiDesc("lan_dhcp_leases_max", "Maximum DHCP pool capacity on a UniFi LAN subnet", []string{"site", "network"})
	wifiClientsDesc         = unifiDesc("wifi_clients_active", "Active wireless clients connected to the UniFi site", []string{"site"})
	wifiRadioChannelDesc    = unifiDesc("wifi_radio_channel", "Current operating Wi-Fi channel for a UniFi radio", radioLabels)
	wifiRadioWidthDesc      = unifiDesc("wifi_radio_channel_width_megahertz", "Configured Wi-Fi channel width in megahertz for a UniFi radio", radioLabels)
	wifiRadioTxPowerDesc    = unifiDesc("wifi_radio_tx_power_dbm", "Current transmit power in dBm for a UniFi radio", radioLabels)
	wifiRadioUtilDesc       = unifiDesc("wifi_radio_channel_utilization_percent", "Wi-Fi radio airtime utilization percentage by component", []string{"site", "device", "band", "component"})
	wifiRadioRetriesDesc    = unifiDesc("wifi_radio_tx_retries_percent", "Wi-Fi radio transmit retry percentage over the latest inform window", radioLabels)
	wifiRadioClientsDesc    = unifiDesc("wifi_radio_clients_active", "Active wireless clients associated with a UniFi radio", radioLabels)
	wifiVapRxDesc           = unifiDesc("wifi_vap_rx_bytes_total", "Monotonic bytes received on a UniFi Wi-Fi VAP (from wireless clients)", vapLabels)
	wifiVapTxDesc           = unifiDesc("wifi_vap_tx_bytes_total", "Monotonic bytes transmitted on a UniFi Wi-Fi VAP (to wireless clients)", vapLabels)
	wifiVapAttemptsDesc     = unifiDesc("wifi_vap_tx_attempts_total", "Monotonic wireless transmit attempts on a UniFi Wi-Fi VAP", vapLabels)
	wifiVapRetriesDesc      = unifiDesc("wifi_vap_tx_retries_total", "Monotonic wireless transmit retries on a UniFi Wi-Fi VAP", vapLabels)
	wifiVapTxDropDesc       = unifiDesc("wifi_vap_tx_dropped_total", "Monotonic wireless transmit drops on a UniFi Wi-Fi VAP", vapLabels)
	wifiVapRxDropDesc       = unifiDesc("wifi_vap_rx_dropped_total", "Monotonic wireless receive drops on a UniFi Wi-Fi VAP", vapLabels)
	wifiVapClientsDesc      = unifiDesc("wifi_vap_clients_active", "Active wireless clients connected to a UniFi Wi-Fi VAP", vapLabels)
	wifiVapSignalDesc       = unifiDesc("wifi_vap_avg_client_signal_dbm", "Average wireless client signal strength in dBm on a UniFi Wi-Fi VAP", vapLabels)
	wifiVapSatisfyDesc      = unifiDesc("wifi_vap_satisfaction_percent", "UniFi Wi-Fi experience score on a VAP (percent)", vapLabels)
	wifiWeakClientsDesc     = unifiDesc("wifi_clients_weak_signal", "Active wireless clients on a band with signal at or below -75 dBm", []string{"site", "band"})
	wifiMinSignalDesc       = unifiDesc("wifi_client_signal_min_dbm", "Weakest active wireless client signal strength in dBm on a band", []string{"site", "band"})
	wifiAnomaliesDesc       = unifiDesc("wifi_client_anomalies", "Total UniFi Wi-Fi client anomalies reported across a band", []string{"site", "band"})
	wanUpDesc               = unifiDesc("wan_up", "UniFi gateway WAN link state (1=up, 0=down)", []string{"site", "device"})
	wanLinkSpeedDesc        = unifiDesc("wan_link_speed_megabits_per_second", "UniFi gateway WAN physical link speed in megabits per second", []string{"site", "device"})
	wanRxBytesDesc          = unifiDesc("wan_rx_bytes_total", "Monotonic bytes received on the UniFi gateway WAN interface (download)", []string{"site", "device"})
	wanTxBytesDesc          = unifiDesc("wan_tx_bytes_total", "Monotonic bytes transmitted on the UniFi gateway WAN interface (upload)", []string{"site", "device"})
	wanRxErrorsDesc         = unifiDesc("wan_rx_errors_total", "Monotonic receive errors on the UniFi gateway WAN interface", []string{"site", "device"})
	wanTxErrorsDesc         = unifiDesc("wan_tx_errors_total", "Monotonic transmit errors on the UniFi gateway WAN interface", []string{"site", "device"})
	wanUptimeDesc           = unifiDesc("wan_uptime_seconds", "UniFi reported WAN uptime in seconds", []string{"site"})
	wanSpeedDownDesc        = unifiDesc("wan_speedtest_download_megabits_per_second", "Latest UniFi gateway WAN speedtest download throughput in megabits per second", []string{"site"})
	wanSpeedUpDesc          = unifiDesc("wan_speedtest_upload_megabits_per_second", "Latest UniFi gateway WAN speedtest upload throughput in megabits per second", []string{"site"})
	wanSpeedLatDesc         = unifiDesc("wan_speedtest_latency_milliseconds", "Latest UniFi gateway WAN speedtest latency in milliseconds", []string{"site"})
	wanSpeedLastRunDesc     = unifiDesc("wan_speedtest_last_run_timestamp_seconds", "Timestamp of the latest UniFi gateway WAN speedtest (epoch seconds)", []string{"site"})
	deviceUpDesc            = unifiDesc("device_up", "Adopted UniFi network device reachability (1=online, 0=offline)", deviceLabels)
	deviceCPUDesc           = unifiDesc("device_cpu_percent", "Adopted UniFi network device CPU utilisation (percent)", deviceLabels)
	deviceMemoryDesc        = unifiDesc("device_memory_percent", "Adopted UniFi network device memory utilisation (percent)", deviceLabels)
	deviceLoadDesc          = unifiDesc("device_load_average", "Adopted UniFi network device system load average", []string{"site", "device", "model", "type", "window"})
	deviceTempDesc          = unifiDesc("device_temperature_celsius", "Adopted UniFi network device hardware temperature (celsius)", []string{"site", "device", "model", "type", "sensor"})
	deviceUptimeDesc        = unifiDesc("device_uptime_seconds", "Adopted UniFi network device uptime (seconds)", deviceLabels)
	deviceClientsDesc       = unifiDesc("device_clients", "Active clients served by an adopted UniFi network device", deviceLabels)
	deviceSatisfyDesc       = unifiDesc("device_satisfaction_percent", "UniFi Wi-Fi/experience satisfaction score (percent)", deviceLabels)
	clientConnectedDesc     = unifiDesc("client_connected", "Connected client presence and attachment topology (1=connected)", clientConnectedLabels)
	clientDownBytesDesc     = unifiDesc("client_download_bytes_total", "Monotonic bytes transmitted by the UniFi router or AP to a connected client (client download, UniFi tx_bytes)", clientBaseLabels)
	clientUpBytesDesc       = unifiDesc("client_upload_bytes_total", "Monotonic bytes received by the UniFi router or AP from a connected client (client upload, UniFi rx_bytes)", clientBaseLabels)
	clientUptimeDesc        = unifiDesc("client_uptime_seconds", "Current connection uptime of a client in seconds", clientBaseLabels)
	clientAnomaliesDesc     = unifiDesc("client_anomalies", "UniFi reported connectivity anomalies for a connected client", clientBaseLabels)
	clientWiredSpeedDesc    = unifiDesc("client_wired_speed_megabits_per_second", "Negotiated Ethernet link speed for a wired client in megabits per second", clientWiredLabels)
	clientWifiSignalDesc    = unifiDesc("client_wifi_signal_dbm", "Wireless client received signal strength in dBm", clientWifiLabels)
	clientWifiSNRDesc       = unifiDesc("client_wifi_snr_db", "Wireless client signal-to-noise ratio in dB (UniFi rssi)", clientWifiLabels)
	clientWifiTxRateDesc    = unifiDesc("client_wifi_tx_rate_megabits_per_second", "Wireless client negotiated transmit PHY rate in megabits per second", clientWifiLabels)
	clientWifiRxRateDesc    = unifiDesc("client_wifi_rx_rate_megabits_per_second", "Wireless client negotiated receive PHY rate in megabits per second", clientWifiLabels)
	clientWifiRetriesDesc   = unifiDesc("client_wifi_tx_retries_percent", "Wireless client transmit retry percentage over the latest inform window", clientWifiLabels)
	clientWifiTxRetriesDesc = unifiDesc("client_wifi_tx_retries_total", "Monotonic wireless transmit retries for a connected client", clientWifiLabels)
	clientWifiAttDesc       = unifiDesc("client_wifi_tx_attempts_total", "Monotonic wireless transmit attempts for a connected client", clientWifiLabels)
	clientWifiNSSDesc       = unifiDesc("client_wifi_nss", "Wireless client negotiated MIMO spatial streams (NSS)", clientWifiLabels)
	clientWifiMCSDesc       = unifiDesc("client_wifi_tx_mcs", "Wireless client negotiated transmit modulation and coding scheme (MCS) index", clientWifiLabels)
	clientWifiWidthDesc     = unifiDesc("client_wifi_channel_width_megahertz", "Wireless client negotiated channel width in megahertz", clientWifiLabels)
	clientWifiSatisfyDesc   = unifiDesc("client_wifi_satisfaction_percent", "UniFi wireless experience score for a connected client (percent)", clientWifiLabels)
	clientWanDownDesc       = unifiDesc("client_wan_download_bytes_total", "Internet (WAN) bytes downloaded by a client since collection began", clientBaseLabels)
	clientWanUpDesc         = unifiDesc("client_wan_upload_bytes_total", "Internet (WAN) bytes uploaded by a client since collection began", clientBaseLabels)
)

// MetricsCollector exports LAN, Wi-Fi, WAN, device and per-client metrics.
type MetricsCollector struct {
	client *Client

	mu          sync.Mutex
	lastSuccess time.Time
	traffic     clientTrafficCounters
}

func NewMetricsCollector(client *Client) *MetricsCollector {
	return &MetricsCollector{client: client}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{
		scrapeSuccessDesc, lastSuccessDesc,
		lanClientsDesc, lanPortUpDesc, lanPortSpeedDesc, lanPortRxDesc, lanPortTxDesc,
		lanPortRxDropDesc, lanPortTxDropDesc, lanPortRxErrDesc, lanPortTxErrDesc, lanDHCPActiveDesc,
		lanDHCPMaxDesc, wifiClientsDesc, wifiRadioChannelDesc, wifiRadioWidthDesc, wifiRadioTxPowerDesc,
		wifiRadioUtilDesc, wifiRadioRetriesDesc, wifiRadioClientsDesc, wifiVapRxDesc, wifiVapTxDesc,
		wifiVapAttemptsDesc, wifiVapRetriesDesc, wifiVapTxDropDesc, wifiVapRxDropDesc, wifiVapClientsDesc,
		wifiVapSignalDesc, wifiVapSatisfyDesc, wifiWeakClientsDesc, wifiMinSignalDesc, wifiAnomaliesDesc,
		wanUpDesc, wanLinkSpeedDesc, wanRxBytesDesc, wanTxBytesDesc, wanRxErrorsDesc,
		wanTxErrorsDesc, wanUptimeDesc, wanSpeedDownDesc, wanSpeedUpDesc, wanSpeedLatDesc,
		wanSpeedLastRunDesc, deviceUpDesc, deviceCPUDesc, deviceMemoryDesc, deviceLoadDesc,
		deviceTempDesc, deviceUptimeDesc, deviceClientsDesc, deviceSatisfyDesc, clientConnectedDesc,
		clientDownBytesDesc, clientUpBytesDesc, clientUptimeDesc, clientAnomaliesDesc, clientWiredSpeedDesc,
		clientWifiSignalDesc, clientWifiSNRDesc, clientWifiTxRateDesc, clientWifiRxRateDesc, clientWifiRetriesDesc,
		clientWifiTxRetriesDesc, clientWifiAttDesc, clientWifiNSSDesc, clientWifiMCSDesc, clientWifiWidthDesc,
		clientWifiSatisfyDesc, clientWanDownDesc, clientWanUpDesc,
	} {
		ch <- desc
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), unifiRequestTimeout)
	defer cancel()

	summary, clients, err := c.client.FetchSiteSummary(ctx)
	ch <- prometheus.MustNewConstMetric(scrapeSuccessDesc, prometheus.GaugeValue, core.BoolMetricValue(err == nil))
	if err == nil {
		c.lastSuccess = summary.ObservedAt.AsTime()
	}
	if !c.lastSuccess.IsZero() {
		ch <- prometheus.MustNewConstMetric(lastSuccessDesc, prometheus.GaugeValue, float64(c.lastSuccess.Unix()))
	}
	if err != nil {
		log.Printf("unifi source read failed: %v", err)
		return
	}

	site := summary.Site

	// LAN
	ch <- prometheus.MustNewConstMetric(lanClientsDesc, prometheus.GaugeValue, float64(summary.WiredClients), site)
	seenPorts := make(map[string]struct{})
	for _, port := range summary.LanPorts {
		portNum := strconv.FormatUint(uint64(port.PortIndex), 10)
		key := port.DeviceName + ":" + portNum
		if _, exists := seenPorts[key]; exists {
			continue
		}
		seenPorts[key] = struct{}{}
		labels := []string{site, port.DeviceName, portNum}
		ch <- prometheus.MustNewConstMetric(lanPortUpDesc, prometheus.GaugeValue, core.BoolMetricValue(port.Up), labels...)
		core.EmitMetricIfPresent(ch, lanPortSpeedDesc, prometheus.GaugeValue, port.SpeedMegabitsPerSecond, labels...)
		core.EmitMetricIfPresent(ch, lanPortRxDesc, prometheus.CounterValue, port.RxBytes, labels...)
		core.EmitMetricIfPresent(ch, lanPortTxDesc, prometheus.CounterValue, port.TxBytes, labels...)
		core.EmitMetricIfPresent(ch, lanPortRxDropDesc, prometheus.CounterValue, port.RxDropped, labels...)
		core.EmitMetricIfPresent(ch, lanPortTxDropDesc, prometheus.CounterValue, port.TxDropped, labels...)
		core.EmitMetricIfPresent(ch, lanPortRxErrDesc, prometheus.CounterValue, port.RxErrors, labels...)
		core.EmitMetricIfPresent(ch, lanPortTxErrDesc, prometheus.CounterValue, port.TxErrors, labels...)
	}
	for _, sub := range summary.LanSubnets {
		core.EmitMetricIfPresent(ch, lanDHCPActiveDesc, prometheus.GaugeValue, sub.DhcpLeasesActive, site, sub.Name)
		core.EmitMetricIfPresent(ch, lanDHCPMaxDesc, prometheus.GaugeValue, sub.DhcpLeasesMax, site, sub.Name)
	}

	// Wi-Fi
	ch <- prometheus.MustNewConstMetric(wifiClientsDesc, prometheus.GaugeValue, float64(summary.WirelessClients), site)
	seenRadios := make(map[string]struct{})
	for _, r := range summary.WifiRadios {
		key := r.DeviceName + ":" + r.Band
		if _, exists := seenRadios[key]; exists {
			continue
		}
		seenRadios[key] = struct{}{}
		labels := []string{site, r.DeviceName, r.Band}
		core.EmitMetricIfPresent(ch, wifiRadioChannelDesc, prometheus.GaugeValue, r.Channel, labels...)
		core.EmitMetricIfPresent(ch, wifiRadioWidthDesc, prometheus.GaugeValue, r.ChannelWidthMegahertz, labels...)
		core.EmitMetricIfPresent(ch, wifiRadioTxPowerDesc, prometheus.GaugeValue, r.TxPowerDbm, labels...)
		core.EmitMetricIfPresent(ch, wifiRadioUtilDesc, prometheus.GaugeValue, r.ChannelUtilizationTotalPercent, append(labels, "total")...)
		core.EmitMetricIfPresent(ch, wifiRadioUtilDesc, prometheus.GaugeValue, r.ChannelUtilizationSelfTxPercent, append(labels, "self_tx")...)
		core.EmitMetricIfPresent(ch, wifiRadioUtilDesc, prometheus.GaugeValue, r.ChannelUtilizationSelfRxPercent, append(labels, "self_rx")...)
		core.EmitMetricIfPresent(ch, wifiRadioUtilDesc, prometheus.GaugeValue, r.ChannelUtilizationInterferencePercent, append(labels, "interference")...)
		core.EmitMetricIfPresent(ch, wifiRadioRetriesDesc, prometheus.GaugeValue, r.TxRetriesPercent, labels...)
		core.EmitMetricIfPresent(ch, wifiRadioClientsDesc, prometheus.GaugeValue, r.ActiveClients, labels...)
	}

	seenVaps := make(map[string]struct{})
	for _, vap := range summary.WifiVaps {
		key := vap.DeviceName + ":" + vap.Band + ":" + vap.Ssid
		if _, exists := seenVaps[key]; exists {
			continue
		}
		seenVaps[key] = struct{}{}
		labels := []string{site, vap.DeviceName, vap.Band, vap.Ssid}
		core.EmitMetricIfPresent(ch, wifiVapRxDesc, prometheus.CounterValue, vap.RxBytes, labels...)
		core.EmitMetricIfPresent(ch, wifiVapTxDesc, prometheus.CounterValue, vap.TxBytes, labels...)
		core.EmitMetricIfPresent(ch, wifiVapAttemptsDesc, prometheus.CounterValue, vap.TxAttempts, labels...)
		core.EmitMetricIfPresent(ch, wifiVapRetriesDesc, prometheus.CounterValue, vap.TxRetries, labels...)
		core.EmitMetricIfPresent(ch, wifiVapTxDropDesc, prometheus.CounterValue, vap.TxDropped, labels...)
		core.EmitMetricIfPresent(ch, wifiVapRxDropDesc, prometheus.CounterValue, vap.RxDropped, labels...)
		core.EmitMetricIfPresent(ch, wifiVapClientsDesc, prometheus.GaugeValue, vap.ActiveClients, labels...)
		core.EmitMetricIfPresent(ch, wifiVapSignalDesc, prometheus.GaugeValue, vap.AvgClientSignalDbm, labels...)
		core.EmitMetricIfPresent(ch, wifiVapSatisfyDesc, prometheus.GaugeValue, vap.SatisfactionPercent, labels...)
	}

	for _, agg := range summary.WifiBandSummaries {
		ch <- prometheus.MustNewConstMetric(wifiWeakClientsDesc, prometheus.GaugeValue, float64(agg.WeakSignalClients), site, agg.Band)
		core.EmitMetricIfPresent(ch, wifiMinSignalDesc, prometheus.GaugeValue, agg.MinSignalDbm, site, agg.Band)
		ch <- prometheus.MustNewConstMetric(wifiAnomaliesDesc, prometheus.GaugeValue, float64(agg.Anomalies), site, agg.Band)
	}

	// WAN
	if wan := summary.Wan; wan != nil {
		labels := []string{site, wan.DeviceName}
		ch <- prometheus.MustNewConstMetric(wanUpDesc, prometheus.GaugeValue, core.BoolMetricValue(wan.Up), labels...)
		core.EmitMetricIfPresent(ch, wanLinkSpeedDesc, prometheus.GaugeValue, wan.LinkSpeedMegabitsPerSecond, labels...)
		core.EmitMetricIfPresent(ch, wanRxBytesDesc, prometheus.CounterValue, wan.RxBytes, labels...)
		core.EmitMetricIfPresent(ch, wanTxBytesDesc, prometheus.CounterValue, wan.TxBytes, labels...)
		core.EmitMetricIfPresent(ch, wanRxErrorsDesc, prometheus.CounterValue, wan.RxErrors, labels...)
		core.EmitMetricIfPresent(ch, wanTxErrorsDesc, prometheus.CounterValue, wan.TxErrors, labels...)
		core.EmitMetricIfPresent(ch, wanUptimeDesc, prometheus.GaugeValue, wan.UptimeSeconds, site)
		if st := wan.LatestSpeedtest; st != nil {
			ch <- prometheus.MustNewConstMetric(wanSpeedDownDesc, prometheus.GaugeValue, st.DownloadMegabitsPerSecond, site)
			ch <- prometheus.MustNewConstMetric(wanSpeedUpDesc, prometheus.GaugeValue, st.UploadMegabitsPerSecond, site)
			core.EmitMetricIfPresent(ch, wanSpeedLatDesc, prometheus.GaugeValue, st.LatencyMilliseconds, site)
			ch <- prometheus.MustNewConstMetric(wanSpeedLastRunDesc, prometheus.GaugeValue, float64(st.RunAt.Seconds), site)
		}
	}

	// Adopted devices
	for _, dev := range summary.Devices {
		labels := []string{site, dev.Name, dev.Model, dev.DeviceType}
		ch <- prometheus.MustNewConstMetric(deviceUpDesc, prometheus.GaugeValue, core.BoolMetricValue(dev.Online), labels...)
		core.EmitMetricIfPresent(ch, deviceCPUDesc, prometheus.GaugeValue, dev.CpuPercent, labels...)
		core.EmitMetricIfPresent(ch, deviceMemoryDesc, prometheus.GaugeValue, dev.MemoryPercent, labels...)
		core.EmitMetricIfPresent(ch, deviceLoadDesc, prometheus.GaugeValue, dev.LoadAverage_1M, append(labels, "1m")...)
		core.EmitMetricIfPresent(ch, deviceLoadDesc, prometheus.GaugeValue, dev.LoadAverage_5M, append(labels, "5m")...)
		core.EmitMetricIfPresent(ch, deviceLoadDesc, prometheus.GaugeValue, dev.LoadAverage_15M, append(labels, "15m")...)
		for _, temp := range dev.Temperatures {
			ch <- prometheus.MustNewConstMetric(deviceTempDesc, prometheus.GaugeValue, temp.Celsius, append(labels, temp.Sensor)...)
		}
		core.EmitMetricIfPresent(ch, deviceUptimeDesc, prometheus.GaugeValue, dev.UptimeSeconds, labels...)
		core.EmitMetricIfPresent(ch, deviceClientsDesc, prometheus.GaugeValue, dev.ActiveClients, labels...)
		core.EmitMetricIfPresent(ch, deviceSatisfyDesc, prometheus.GaugeValue, dev.SatisfactionPercent, labels...)
	}

	for _, cli := range clients {
		connection, port := cli.connection(), ""
		if cli.SwitchPort != nil {
			port = strconv.FormatUint(uint64(*cli.SwitchPort), 10)
		}
		labels := []string{site, cli.MAC, cli.Name, connection}
		ch <- prometheus.MustNewConstMetric(clientConnectedDesc, prometheus.GaugeValue, 1.0, site, cli.MAC, cli.Name, connection, cli.Band, cli.SSID, port)
		core.EmitMetricIfPresent(ch, clientDownBytesDesc, prometheus.CounterValue, cli.DownloadBytes, labels...)
		core.EmitMetricIfPresent(ch, clientUpBytesDesc, prometheus.CounterValue, cli.UploadBytes, labels...)
		core.EmitMetricIfPresent(ch, clientUptimeDesc, prometheus.GaugeValue, cli.UptimeSeconds, labels...)
		core.EmitMetricIfPresent(ch, clientAnomaliesDesc, prometheus.GaugeValue, cli.Anomalies, labels...)

		if cli.IsWired {
			core.EmitMetricIfPresent(ch, clientWiredSpeedDesc, prometheus.GaugeValue, cli.WiredSpeedMegabits, site, cli.MAC, cli.Name, port)
			continue
		}
		wifiLabels := []string{site, cli.MAC, cli.Name, cli.Band, cli.SSID}
		core.EmitMetricIfPresent(ch, clientWifiSignalDesc, prometheus.GaugeValue, cli.SignalDBM, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiSNRDesc, prometheus.GaugeValue, cli.SNRDB, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiTxRateDesc, prometheus.GaugeValue, cli.TxRateMegabits, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiRxRateDesc, prometheus.GaugeValue, cli.RxRateMegabits, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiRetriesDesc, prometheus.GaugeValue, cli.TxRetriesPercent, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiTxRetriesDesc, prometheus.CounterValue, cli.TxRetries, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiAttDesc, prometheus.CounterValue, cli.TxAttempts, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiNSSDesc, prometheus.GaugeValue, cli.NSS, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiMCSDesc, prometheus.GaugeValue, cli.TxMCS, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiWidthDesc, prometheus.GaugeValue, cli.ChannelWidthMegahertz, wifiLabels...)
		core.EmitMetricIfPresent(ch, clientWifiSatisfyDesc, prometheus.GaugeValue, cli.SatisfactionPercent, wifiLabels...)
	}

	if err := c.collectClientWAN(ctx, summary, clients, ch); err != nil {
		log.Printf("unifi client internet usage read failed: %v", err)
	}
}
