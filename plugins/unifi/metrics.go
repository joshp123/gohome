package unifi

import (
	"context"
	"strconv"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
)

// MetricsCollector exports low-cardinality orthogonal LAN, Wi-Fi, WAN, and router hardware metrics.
type MetricsCollector struct {
	client *Client

	mu          sync.Mutex
	scrapeOK    prometheus.Gauge
	lastSuccess prometheus.Gauge

	// LAN
	lanClientsDesc    *prometheus.Desc
	lanPortUpDesc     *prometheus.Desc
	lanPortSpeedDesc  *prometheus.Desc
	lanPortRxDesc     *prometheus.Desc
	lanPortTxDesc     *prometheus.Desc
	lanPortRxDropDesc *prometheus.Desc
	lanPortTxDropDesc *prometheus.Desc
	lanPortRxErrDesc  *prometheus.Desc
	lanPortTxErrDesc  *prometheus.Desc
	lanDHCPActiveDesc *prometheus.Desc
	lanDHCPMaxDesc    *prometheus.Desc

	// Wi-Fi
	wifiClientsDesc       *prometheus.Desc
	wifiRadioChannelDesc  *prometheus.Desc
	wifiRadioWidthDesc    *prometheus.Desc
	wifiRadioTxPowerDesc  *prometheus.Desc
	wifiRadioUtilDesc     *prometheus.Desc
	wifiRadioRetriesDesc  *prometheus.Desc
	wifiRadioClientsDesc  *prometheus.Desc
	wifiVapRxDesc         *prometheus.Desc
	wifiVapTxDesc         *prometheus.Desc
	wifiVapAttemptsDesc   *prometheus.Desc
	wifiVapRetriesDesc    *prometheus.Desc
	wifiVapTxDropDesc     *prometheus.Desc
	wifiVapRxDropDesc     *prometheus.Desc
	wifiVapClientsDesc    *prometheus.Desc
	wifiVapSignalDesc     *prometheus.Desc
	wifiVapSatisfyDesc    *prometheus.Desc
	wifiWeakClientsDesc   *prometheus.Desc
	wifiMinSignalDesc     *prometheus.Desc
	wifiAnomaliesDesc     *prometheus.Desc

	// WAN
	wanUpDesc          *prometheus.Desc
	wanLinkSpeedDesc   *prometheus.Desc
	wanRxBytesDesc     *prometheus.Desc
	wanTxBytesDesc     *prometheus.Desc
	wanRxErrorsDesc    *prometheus.Desc
	wanTxErrorsDesc    *prometheus.Desc
	wanUptimeDesc      *prometheus.Desc
	wanSpeedDownDesc   *prometheus.Desc
	wanSpeedUpDesc     *prometheus.Desc
	wanSpeedLatDesc    *prometheus.Desc
	wanSpeedLastRunDesc *prometheus.Desc

	// Router / adopted devices
	deviceUpDesc      *prometheus.Desc
	deviceCPUDesc     *prometheus.Desc
	deviceMemoryDesc  *prometheus.Desc
	deviceLoadDesc    *prometheus.Desc
	deviceTempDesc    *prometheus.Desc
	deviceUptimeDesc  *prometheus.Desc
	deviceClientsDesc *prometheus.Desc
	deviceSatisfyDesc *prometheus.Desc

	// Connected clients (per-device RF/link health + aggregate byte counters; zero sites/domains/DPI)
	clientConnectedDesc   *prometheus.Desc
	clientDownBytesDesc   *prometheus.Desc
	clientUpBytesDesc     *prometheus.Desc
	clientUptimeDesc      *prometheus.Desc
	clientAnomaliesDesc   *prometheus.Desc
	clientWiredSpeedDesc  *prometheus.Desc
	clientWifiSignalDesc  *prometheus.Desc
	clientWifiSNRDesc     *prometheus.Desc
	clientWifiTxRateDesc    *prometheus.Desc
	clientWifiRxRateDesc    *prometheus.Desc
	clientWifiRetriesDesc   *prometheus.Desc
	clientWifiTxRetriesDesc *prometheus.Desc
	clientWifiAttDesc       *prometheus.Desc
	clientWifiNSSDesc       *prometheus.Desc
	clientWifiMCSDesc       *prometheus.Desc
	clientWifiWidthDesc     *prometheus.Desc
	clientWifiSatisfyDesc   *prometheus.Desc
	clientWanDown5mDesc     *prometheus.Desc
	clientWanUp5mDesc       *prometheus.Desc
}

// NewMetricsCollector creates a UniFi Prometheus collector backed by client.
func NewMetricsCollector(client *Client) *MetricsCollector {
	portLabels := []string{"site", "device", "port"}
	radioLabels := []string{"site", "device", "band"}
	vapLabels := []string{"site", "device", "band", "ssid"}
	deviceLabels := []string{"site", "device", "model", "type"}
	clientBaseLabels := []string{"site", "mac", "client", "connection"}
	clientConnectedLabels := []string{"site", "mac", "client", "connection", "band", "ssid", "port"}
	clientWiredLabels := []string{"site", "mac", "client", "port"}
	clientWifiLabels := []string{"site", "mac", "client", "band", "ssid"}

	return &MetricsCollector{
		client: client,
		scrapeOK: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gohome_unifi_scrape_success",
			Help: "Last UniFi controller scrape success (1=ok, 0=error)",
		}),
		lastSuccess: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gohome_unifi_last_success_timestamp_seconds",
			Help: "Last successful UniFi controller read (epoch seconds)",
		}),

		// LAN
		lanClientsDesc: prometheus.NewDesc(
			"gohome_unifi_lan_clients_active",
			"Active wired LAN clients connected to the UniFi site",
			[]string{"site"}, nil,
		),
		lanPortUpDesc: prometheus.NewDesc(
			"gohome_unifi_lan_port_up",
			"UniFi LAN switch port link state (1=up, 0=down)",
			portLabels, nil,
		),
		lanPortSpeedDesc: prometheus.NewDesc(
			"gohome_unifi_lan_port_speed_megabits_per_second",
			"UniFi LAN switch port negotiated link speed in megabits per second",
			portLabels, nil,
		),
		lanPortRxDesc: prometheus.NewDesc(
			"gohome_unifi_lan_port_rx_bytes_total",
			"Monotonic bytes received on a UniFi LAN switch port (hardware switch MIB)",
			portLabels, nil,
		),
		lanPortTxDesc: prometheus.NewDesc(
			"gohome_unifi_lan_port_tx_bytes_total",
			"Monotonic bytes transmitted on a UniFi LAN switch port (hardware switch MIB)",
			portLabels, nil,
		),
		lanPortRxDropDesc: prometheus.NewDesc(
			"gohome_unifi_lan_port_rx_dropped_total",
			"Monotonic received frames dropped on a UniFi LAN switch port",
			portLabels, nil,
		),
		lanPortTxDropDesc: prometheus.NewDesc(
			"gohome_unifi_lan_port_tx_dropped_total",
			"Monotonic transmitted frames dropped on a UniFi LAN switch port",
			portLabels, nil,
		),
		lanPortRxErrDesc: prometheus.NewDesc(
			"gohome_unifi_lan_port_rx_errors_total",
			"Monotonic receive errors on a UniFi LAN switch port",
			portLabels, nil,
		),
		lanPortTxErrDesc: prometheus.NewDesc(
			"gohome_unifi_lan_port_tx_errors_total",
			"Monotonic transmit errors on a UniFi LAN switch port",
			portLabels, nil,
		),
		lanDHCPActiveDesc: prometheus.NewDesc(
			"gohome_unifi_lan_dhcp_leases_active",
			"Active DHCP leases on a UniFi LAN subnet",
			[]string{"site", "network"}, nil,
		),
		lanDHCPMaxDesc: prometheus.NewDesc(
			"gohome_unifi_lan_dhcp_leases_max",
			"Maximum DHCP pool capacity on a UniFi LAN subnet",
			[]string{"site", "network"}, nil,
		),

		// Wi-Fi
		wifiClientsDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_clients_active",
			"Active wireless clients connected to the UniFi site",
			[]string{"site"}, nil,
		),
		wifiRadioChannelDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_radio_channel",
			"Current operating Wi-Fi channel for a UniFi radio",
			radioLabels, nil,
		),
		wifiRadioWidthDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_radio_channel_width_megahertz",
			"Configured Wi-Fi channel width in megahertz for a UniFi radio",
			radioLabels, nil,
		),
		wifiRadioTxPowerDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_radio_tx_power_dbm",
			"Current transmit power in dBm for a UniFi radio",
			radioLabels, nil,
		),
		wifiRadioUtilDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_radio_channel_utilization_percent",
			"Wi-Fi radio airtime utilization percentage by component",
			[]string{"site", "device", "band", "component"}, nil,
		),
		wifiRadioRetriesDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_radio_tx_retries_percent",
			"Wi-Fi radio transmit retry percentage over the latest inform window",
			radioLabels, nil,
		),
		wifiRadioClientsDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_radio_clients_active",
			"Active wireless clients associated with a UniFi radio",
			radioLabels, nil,
		),
		wifiVapRxDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_vap_rx_bytes_total",
			"Monotonic bytes received on a UniFi Wi-Fi VAP (from wireless clients)",
			vapLabels, nil,
		),
		wifiVapTxDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_vap_tx_bytes_total",
			"Monotonic bytes transmitted on a UniFi Wi-Fi VAP (to wireless clients)",
			vapLabels, nil,
		),
		wifiVapAttemptsDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_vap_tx_attempts_total",
			"Monotonic wireless transmit attempts on a UniFi Wi-Fi VAP",
			vapLabels, nil,
		),
		wifiVapRetriesDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_vap_tx_retries_total",
			"Monotonic wireless transmit retries on a UniFi Wi-Fi VAP",
			vapLabels, nil,
		),
		wifiVapTxDropDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_vap_tx_dropped_total",
			"Monotonic wireless transmit drops on a UniFi Wi-Fi VAP",
			vapLabels, nil,
		),
		wifiVapRxDropDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_vap_rx_dropped_total",
			"Monotonic wireless receive drops on a UniFi Wi-Fi VAP",
			vapLabels, nil,
		),
		wifiVapClientsDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_vap_clients_active",
			"Active wireless clients connected to a UniFi Wi-Fi VAP",
			vapLabels, nil,
		),
		wifiVapSignalDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_vap_avg_client_signal_dbm",
			"Average wireless client signal strength in dBm on a UniFi Wi-Fi VAP",
			vapLabels, nil,
		),
		wifiVapSatisfyDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_vap_satisfaction_percent",
			"UniFi Wi-Fi experience score on a VAP (percent)",
			vapLabels, nil,
		),
		wifiWeakClientsDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_clients_weak_signal",
			"Active wireless clients on a band with signal at or below -75 dBm",
			[]string{"site", "band"}, nil,
		),
		wifiMinSignalDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_client_signal_min_dbm",
			"Weakest active wireless client signal strength in dBm on a band",
			[]string{"site", "band"}, nil,
		),
		wifiAnomaliesDesc: prometheus.NewDesc(
			"gohome_unifi_wifi_client_anomalies",
			"Total UniFi Wi-Fi client anomalies reported across a band",
			[]string{"site", "band"}, nil,
		),

		// WAN
		wanUpDesc: prometheus.NewDesc(
			"gohome_unifi_wan_up",
			"UniFi gateway WAN link state (1=up, 0=down)",
			[]string{"site", "device"}, nil,
		),
		wanLinkSpeedDesc: prometheus.NewDesc(
			"gohome_unifi_wan_link_speed_megabits_per_second",
			"UniFi gateway WAN physical link speed in megabits per second",
			[]string{"site", "device"}, nil,
		),
		wanRxBytesDesc: prometheus.NewDesc(
			"gohome_unifi_wan_rx_bytes_total",
			"Monotonic bytes received on the UniFi gateway WAN interface (download)",
			[]string{"site", "device"}, nil,
		),
		wanTxBytesDesc: prometheus.NewDesc(
			"gohome_unifi_wan_tx_bytes_total",
			"Monotonic bytes transmitted on the UniFi gateway WAN interface (upload)",
			[]string{"site", "device"}, nil,
		),
		wanRxErrorsDesc: prometheus.NewDesc(
			"gohome_unifi_wan_rx_errors_total",
			"Monotonic receive errors on the UniFi gateway WAN interface",
			[]string{"site", "device"}, nil,
		),
		wanTxErrorsDesc: prometheus.NewDesc(
			"gohome_unifi_wan_tx_errors_total",
			"Monotonic transmit errors on the UniFi gateway WAN interface",
			[]string{"site", "device"}, nil,
		),
		wanUptimeDesc: prometheus.NewDesc(
			"gohome_unifi_wan_uptime_seconds",
			"UniFi reported WAN uptime in seconds",
			[]string{"site"}, nil,
		),
		wanSpeedDownDesc: prometheus.NewDesc(
			"gohome_unifi_wan_speedtest_download_megabits_per_second",
			"Latest UniFi gateway WAN speedtest download throughput in megabits per second",
			[]string{"site"}, nil,
		),
		wanSpeedUpDesc: prometheus.NewDesc(
			"gohome_unifi_wan_speedtest_upload_megabits_per_second",
			"Latest UniFi gateway WAN speedtest upload throughput in megabits per second",
			[]string{"site"}, nil,
		),
		wanSpeedLatDesc: prometheus.NewDesc(
			"gohome_unifi_wan_speedtest_latency_milliseconds",
			"Latest UniFi gateway WAN speedtest latency in milliseconds",
			[]string{"site"}, nil,
		),
		wanSpeedLastRunDesc: prometheus.NewDesc(
			"gohome_unifi_wan_speedtest_last_run_timestamp_seconds",
			"Timestamp of the latest UniFi gateway WAN speedtest (epoch seconds)",
			[]string{"site"}, nil,
		),

		// Router / devices
		deviceUpDesc: prometheus.NewDesc(
			"gohome_unifi_device_up",
			"Adopted UniFi network device reachability (1=online, 0=offline)",
			deviceLabels, nil,
		),
		deviceCPUDesc: prometheus.NewDesc(
			"gohome_unifi_device_cpu_percent",
			"Adopted UniFi network device CPU utilisation (percent)",
			deviceLabels, nil,
		),
		deviceMemoryDesc: prometheus.NewDesc(
			"gohome_unifi_device_memory_percent",
			"Adopted UniFi network device memory utilisation (percent)",
			deviceLabels, nil,
		),
		deviceLoadDesc: prometheus.NewDesc(
			"gohome_unifi_device_load_average",
			"Adopted UniFi network device system load average",
			[]string{"site", "device", "model", "type", "window"}, nil,
		),
		deviceTempDesc: prometheus.NewDesc(
			"gohome_unifi_device_temperature_celsius",
			"Adopted UniFi network device hardware temperature (celsius)",
			[]string{"site", "device", "model", "type", "sensor"}, nil,
		),
		deviceUptimeDesc: prometheus.NewDesc(
			"gohome_unifi_device_uptime_seconds",
			"Adopted UniFi network device uptime (seconds)",
			deviceLabels, nil,
		),
		deviceClientsDesc: prometheus.NewDesc(
			"gohome_unifi_device_clients",
			"Active clients served by an adopted UniFi network device",
			deviceLabels, nil,
		),
		deviceSatisfyDesc: prometheus.NewDesc(
			"gohome_unifi_device_satisfaction_percent",
			"UniFi Wi-Fi/experience satisfaction score (percent)",
			deviceLabels, nil,
		),

		// Connected clients
		clientConnectedDesc: prometheus.NewDesc(
			"gohome_unifi_client_connected",
			"Connected client presence and attachment topology (1=connected)",
			clientConnectedLabels, nil,
		),
		clientDownBytesDesc: prometheus.NewDesc(
			"gohome_unifi_client_download_bytes_total",
			"Monotonic bytes transmitted by the UniFi router or AP to a connected client (client download, UniFi tx_bytes)",
			clientBaseLabels, nil,
		),
		clientUpBytesDesc: prometheus.NewDesc(
			"gohome_unifi_client_upload_bytes_total",
			"Monotonic bytes received by the UniFi router or AP from a connected client (client upload, UniFi rx_bytes)",
			clientBaseLabels, nil,
		),
		clientUptimeDesc: prometheus.NewDesc(
			"gohome_unifi_client_uptime_seconds",
			"Current connection uptime of a client in seconds",
			clientBaseLabels, nil,
		),
		clientAnomaliesDesc: prometheus.NewDesc(
			"gohome_unifi_client_anomalies",
			"UniFi reported connectivity anomalies for a connected client",
			clientBaseLabels, nil,
		),
		clientWiredSpeedDesc: prometheus.NewDesc(
			"gohome_unifi_client_wired_speed_megabits_per_second",
			"Negotiated Ethernet link speed for a wired client in megabits per second",
			clientWiredLabels, nil,
		),
		clientWifiSignalDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_signal_dbm",
			"Wireless client received signal strength in dBm",
			clientWifiLabels, nil,
		),
		clientWifiSNRDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_snr_db",
			"Wireless client signal-to-noise ratio in dB (UniFi rssi)",
			clientWifiLabels, nil,
		),
		clientWifiTxRateDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_tx_rate_megabits_per_second",
			"Wireless client negotiated transmit PHY rate in megabits per second",
			clientWifiLabels, nil,
		),
		clientWifiRxRateDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_rx_rate_megabits_per_second",
			"Wireless client negotiated receive PHY rate in megabits per second",
			clientWifiLabels, nil,
		),
		clientWifiRetriesDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_tx_retries_percent",
			"Wireless client transmit retry percentage over the latest inform window",
			clientWifiLabels, nil,
		),
		clientWifiTxRetriesDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_tx_retries_total",
			"Monotonic wireless transmit retries for a connected client",
			clientWifiLabels, nil,
		),
		clientWifiAttDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_tx_attempts_total",
			"Monotonic wireless transmit attempts for a connected client",
			clientWifiLabels, nil,
		),
		clientWifiNSSDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_nss",
			"Wireless client negotiated MIMO spatial streams (NSS)",
			clientWifiLabels, nil,
		),
		clientWifiMCSDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_tx_mcs",
			"Wireless client negotiated transmit modulation and coding scheme (MCS) index",
			clientWifiLabels, nil,
		),
		clientWifiWidthDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_channel_width_megahertz",
			"Wireless client negotiated channel width in megahertz",
			clientWifiLabels, nil,
		),
		clientWifiSatisfyDesc: prometheus.NewDesc(
			"gohome_unifi_client_wifi_satisfaction_percent",
			"UniFi wireless experience score for a connected client (percent)",
			clientWifiLabels, nil,
		),
		clientWanDown5mDesc: prometheus.NewDesc(
			"gohome_unifi_client_wan_download_bytes_5m",
			"Internet (WAN) bytes downloaded by a client during a settled 5-minute UTC interval (stamped at bucket close)",
			clientBaseLabels, nil,
		),
		clientWanUp5mDesc: prometheus.NewDesc(
			"gohome_unifi_client_wan_upload_bytes_5m",
			"Internet (WAN) bytes uploaded by a client during a settled 5-minute UTC interval (stamped at bucket close)",
			clientBaseLabels, nil,
		),
	}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	c.scrapeOK.Describe(ch)
	c.lastSuccess.Describe(ch)
	descs := []*prometheus.Desc{
		c.lanClientsDesc, c.lanPortUpDesc, c.lanPortSpeedDesc, c.lanPortRxDesc, c.lanPortTxDesc,
		c.lanPortRxDropDesc, c.lanPortTxDropDesc, c.lanPortRxErrDesc, c.lanPortTxErrDesc,
		c.lanDHCPActiveDesc, c.lanDHCPMaxDesc,
		c.wifiClientsDesc, c.wifiRadioChannelDesc, c.wifiRadioWidthDesc, c.wifiRadioTxPowerDesc,
		c.wifiRadioUtilDesc, c.wifiRadioRetriesDesc, c.wifiRadioClientsDesc,
		c.wifiVapRxDesc, c.wifiVapTxDesc, c.wifiVapAttemptsDesc, c.wifiVapRetriesDesc,
		c.wifiVapTxDropDesc, c.wifiVapRxDropDesc, c.wifiVapClientsDesc, c.wifiVapSignalDesc,
		c.wifiVapSatisfyDesc, c.wifiWeakClientsDesc, c.wifiMinSignalDesc, c.wifiAnomaliesDesc,
		c.wanUpDesc, c.wanLinkSpeedDesc, c.wanRxBytesDesc, c.wanTxBytesDesc,
		c.wanRxErrorsDesc, c.wanTxErrorsDesc, c.wanUptimeDesc,
		c.wanSpeedDownDesc, c.wanSpeedUpDesc, c.wanSpeedLatDesc, c.wanSpeedLastRunDesc,
		c.deviceUpDesc, c.deviceCPUDesc, c.deviceMemoryDesc, c.deviceLoadDesc,
		c.deviceTempDesc, c.deviceUptimeDesc, c.deviceClientsDesc, c.deviceSatisfyDesc,
		c.clientConnectedDesc, c.clientDownBytesDesc, c.clientUpBytesDesc,
		c.clientUptimeDesc, c.clientAnomaliesDesc, c.clientWiredSpeedDesc,
		c.clientWifiSignalDesc, c.clientWifiSNRDesc, c.clientWifiTxRateDesc, c.clientWifiRxRateDesc,
		c.clientWifiRetriesDesc, c.clientWifiTxRetriesDesc, c.clientWifiAttDesc, c.clientWifiNSSDesc, c.clientWifiMCSDesc,
		c.clientWifiWidthDesc, c.clientWifiSatisfyDesc, c.clientWanDown5mDesc, c.clientWanUp5mDesc,
	}
	for _, d := range descs {
		ch <- d
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), unifiRequestTimeout)
	defer cancel()

	summary, err := c.client.FetchSiteSummary(ctx)

	c.mu.Lock()
	if err != nil {
		c.scrapeOK.Set(0)
		c.scrapeOK.Collect(ch)
		c.lastSuccess.Collect(ch)
		c.mu.Unlock()
		return
	}
	c.scrapeOK.Set(1)
	c.lastSuccess.Set(float64(summary.ObservedAt.Unix()))
	c.mu.Unlock()

	c.scrapeOK.Collect(ch)
	c.lastSuccess.Collect(ch)

	site := summary.Site

	// LAN
	ch <- prometheus.MustNewConstMetric(c.lanClientsDesc, prometheus.GaugeValue, float64(summary.WiredClients), site)
	seenPorts := make(map[string]struct{})
	for _, port := range summary.LanPorts {
		portNum := strconv.FormatUint(uint64(port.PortIndex), 10)
		key := port.DeviceName + ":" + portNum
		if _, exists := seenPorts[key]; exists {
			continue
		}
		seenPorts[key] = struct{}{}
		ch <- prometheus.MustNewConstMetric(c.lanPortUpDesc, prometheus.GaugeValue, boolFloat(port.Up), site, port.DeviceName, portNum)
		if port.SpeedMegabitsPerSecond != nil {
			ch <- prometheus.MustNewConstMetric(c.lanPortSpeedDesc, prometheus.GaugeValue, *port.SpeedMegabitsPerSecond, site, port.DeviceName, portNum)
		}
		if port.RxBytes != nil {
			ch <- prometheus.MustNewConstMetric(c.lanPortRxDesc, prometheus.CounterValue, float64(*port.RxBytes), site, port.DeviceName, portNum)
		}
		if port.TxBytes != nil {
			ch <- prometheus.MustNewConstMetric(c.lanPortTxDesc, prometheus.CounterValue, float64(*port.TxBytes), site, port.DeviceName, portNum)
		}
		if port.RxDropped != nil {
			ch <- prometheus.MustNewConstMetric(c.lanPortRxDropDesc, prometheus.CounterValue, float64(*port.RxDropped), site, port.DeviceName, portNum)
		}
		if port.TxDropped != nil {
			ch <- prometheus.MustNewConstMetric(c.lanPortTxDropDesc, prometheus.CounterValue, float64(*port.TxDropped), site, port.DeviceName, portNum)
		}
		if port.RxErrors != nil {
			ch <- prometheus.MustNewConstMetric(c.lanPortRxErrDesc, prometheus.CounterValue, float64(*port.RxErrors), site, port.DeviceName, portNum)
		}
		if port.TxErrors != nil {
			ch <- prometheus.MustNewConstMetric(c.lanPortTxErrDesc, prometheus.CounterValue, float64(*port.TxErrors), site, port.DeviceName, portNum)
		}
	}
	for _, sub := range summary.LanSubnets {
		if sub.DHCPLeasesActive != nil {
			ch <- prometheus.MustNewConstMetric(c.lanDHCPActiveDesc, prometheus.GaugeValue, float64(*sub.DHCPLeasesActive), site, sub.Name)
		}
		if sub.DHCPLeasesMax != nil {
			ch <- prometheus.MustNewConstMetric(c.lanDHCPMaxDesc, prometheus.GaugeValue, float64(*sub.DHCPLeasesMax), site, sub.Name)
		}
	}

	// Wi-Fi
	ch <- prometheus.MustNewConstMetric(c.wifiClientsDesc, prometheus.GaugeValue, float64(summary.WirelessClients), site)
	seenRadios := make(map[string]struct{})
	for _, r := range summary.WifiRadios {
		key := r.DeviceName + ":" + r.Band
		if _, exists := seenRadios[key]; exists {
			continue
		}
		seenRadios[key] = struct{}{}
		if r.Channel != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiRadioChannelDesc, prometheus.GaugeValue, float64(*r.Channel), site, r.DeviceName, r.Band)
		}
		if r.ChannelWidthMegahertz != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiRadioWidthDesc, prometheus.GaugeValue, float64(*r.ChannelWidthMegahertz), site, r.DeviceName, r.Band)
		}
		if r.TxPowerDBM != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiRadioTxPowerDesc, prometheus.GaugeValue, *r.TxPowerDBM, site, r.DeviceName, r.Band)
		}
		if r.ChannelUtilizationTotalPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiRadioUtilDesc, prometheus.GaugeValue, *r.ChannelUtilizationTotalPercent, site, r.DeviceName, r.Band, "total")
		}
		if r.ChannelUtilizationSelfTxPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiRadioUtilDesc, prometheus.GaugeValue, *r.ChannelUtilizationSelfTxPercent, site, r.DeviceName, r.Band, "self_tx")
		}
		if r.ChannelUtilizationSelfRxPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiRadioUtilDesc, prometheus.GaugeValue, *r.ChannelUtilizationSelfRxPercent, site, r.DeviceName, r.Band, "self_rx")
		}
		if r.ChannelUtilizationInterferencePercent != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiRadioUtilDesc, prometheus.GaugeValue, *r.ChannelUtilizationInterferencePercent, site, r.DeviceName, r.Band, "interference")
		}
		if r.TxRetriesPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiRadioRetriesDesc, prometheus.GaugeValue, *r.TxRetriesPercent, site, r.DeviceName, r.Band)
		}
		if r.ActiveClients != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiRadioClientsDesc, prometheus.GaugeValue, float64(*r.ActiveClients), site, r.DeviceName, r.Band)
		}
	}

	seenVaps := make(map[string]struct{})
	for _, vap := range summary.WifiVaps {
		key := vap.DeviceName + ":" + vap.Band + ":" + vap.SSID
		if _, exists := seenVaps[key]; exists {
			continue
		}
		seenVaps[key] = struct{}{}
		if vap.RxBytes != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiVapRxDesc, prometheus.CounterValue, float64(*vap.RxBytes), site, vap.DeviceName, vap.Band, vap.SSID)
		}
		if vap.TxBytes != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiVapTxDesc, prometheus.CounterValue, float64(*vap.TxBytes), site, vap.DeviceName, vap.Band, vap.SSID)
		}
		if vap.TxAttempts != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiVapAttemptsDesc, prometheus.CounterValue, float64(*vap.TxAttempts), site, vap.DeviceName, vap.Band, vap.SSID)
		}
		if vap.TxRetries != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiVapRetriesDesc, prometheus.CounterValue, float64(*vap.TxRetries), site, vap.DeviceName, vap.Band, vap.SSID)
		}
		if vap.TxDropped != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiVapTxDropDesc, prometheus.CounterValue, float64(*vap.TxDropped), site, vap.DeviceName, vap.Band, vap.SSID)
		}
		if vap.RxDropped != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiVapRxDropDesc, prometheus.CounterValue, float64(*vap.RxDropped), site, vap.DeviceName, vap.Band, vap.SSID)
		}
		if vap.ActiveClients != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiVapClientsDesc, prometheus.GaugeValue, float64(*vap.ActiveClients), site, vap.DeviceName, vap.Band, vap.SSID)
		}
		if vap.AvgClientSignalDBM != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiVapSignalDesc, prometheus.GaugeValue, *vap.AvgClientSignalDBM, site, vap.DeviceName, vap.Band, vap.SSID)
		}
		if vap.SatisfactionPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiVapSatisfyDesc, prometheus.GaugeValue, *vap.SatisfactionPercent, site, vap.DeviceName, vap.Band, vap.SSID)
		}
	}

	for _, agg := range summary.WifiBandSummaries {
		ch <- prometheus.MustNewConstMetric(c.wifiWeakClientsDesc, prometheus.GaugeValue, float64(agg.WeakSignalClients), site, agg.Band)
		if agg.MinSignalDBM != nil {
			ch <- prometheus.MustNewConstMetric(c.wifiMinSignalDesc, prometheus.GaugeValue, *agg.MinSignalDBM, site, agg.Band)
		}
		ch <- prometheus.MustNewConstMetric(c.wifiAnomaliesDesc, prometheus.GaugeValue, float64(agg.Anomalies), site, agg.Band)
	}

	// WAN
	if wan := summary.Wan; wan != nil {
		ch <- prometheus.MustNewConstMetric(c.wanUpDesc, prometheus.GaugeValue, boolFloat(wan.Up), site, wan.DeviceName)
		if wan.LinkSpeedMegabitsPerSecond != nil {
			ch <- prometheus.MustNewConstMetric(c.wanLinkSpeedDesc, prometheus.GaugeValue, *wan.LinkSpeedMegabitsPerSecond, site, wan.DeviceName)
		}
		if wan.RxBytes != nil {
			ch <- prometheus.MustNewConstMetric(c.wanRxBytesDesc, prometheus.CounterValue, float64(*wan.RxBytes), site, wan.DeviceName)
		}
		if wan.TxBytes != nil {
			ch <- prometheus.MustNewConstMetric(c.wanTxBytesDesc, prometheus.CounterValue, float64(*wan.TxBytes), site, wan.DeviceName)
		}
		if wan.RxErrors != nil {
			ch <- prometheus.MustNewConstMetric(c.wanRxErrorsDesc, prometheus.CounterValue, float64(*wan.RxErrors), site, wan.DeviceName)
		}
		if wan.TxErrors != nil {
			ch <- prometheus.MustNewConstMetric(c.wanTxErrorsDesc, prometheus.CounterValue, float64(*wan.TxErrors), site, wan.DeviceName)
		}
		if wan.UptimeSeconds != nil {
			ch <- prometheus.MustNewConstMetric(c.wanUptimeDesc, prometheus.GaugeValue, *wan.UptimeSeconds, site)
		}
		if st := wan.LatestSpeedtest; st != nil {
			ch <- prometheus.MustNewConstMetric(c.wanSpeedDownDesc, prometheus.GaugeValue, st.DownloadMegabitsPerSec, site)
			ch <- prometheus.MustNewConstMetric(c.wanSpeedUpDesc, prometheus.GaugeValue, st.UploadMegabitsPerSec, site)
			ch <- prometheus.MustNewConstMetric(c.wanSpeedLatDesc, prometheus.GaugeValue, st.LatencyMilliseconds, site)
			ch <- prometheus.MustNewConstMetric(c.wanSpeedLastRunDesc, prometheus.GaugeValue, float64(st.RunAt.Unix()), site)
		}
	}

	// Adopted devices
	for _, dev := range summary.Devices {
		ch <- prometheus.MustNewConstMetric(c.deviceUpDesc, prometheus.GaugeValue, boolFloat(dev.Online), site, dev.Name, dev.Model, dev.DeviceType)
		if dev.CPUPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.deviceCPUDesc, prometheus.GaugeValue, *dev.CPUPercent, site, dev.Name, dev.Model, dev.DeviceType)
		}
		if dev.MemoryPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.deviceMemoryDesc, prometheus.GaugeValue, *dev.MemoryPercent, site, dev.Name, dev.Model, dev.DeviceType)
		}
		if dev.LoadAverage1m != nil {
			ch <- prometheus.MustNewConstMetric(c.deviceLoadDesc, prometheus.GaugeValue, *dev.LoadAverage1m, site, dev.Name, dev.Model, dev.DeviceType, "1m")
		}
		if dev.LoadAverage5m != nil {
			ch <- prometheus.MustNewConstMetric(c.deviceLoadDesc, prometheus.GaugeValue, *dev.LoadAverage5m, site, dev.Name, dev.Model, dev.DeviceType, "5m")
		}
		if dev.LoadAverage15m != nil {
			ch <- prometheus.MustNewConstMetric(c.deviceLoadDesc, prometheus.GaugeValue, *dev.LoadAverage15m, site, dev.Name, dev.Model, dev.DeviceType, "15m")
		}
		for _, temp := range dev.Temperatures {
			ch <- prometheus.MustNewConstMetric(c.deviceTempDesc, prometheus.GaugeValue, temp.Celsius, site, dev.Name, dev.Model, dev.DeviceType, temp.Sensor)
		}
		if dev.UptimeSeconds != nil {
			ch <- prometheus.MustNewConstMetric(c.deviceUptimeDesc, prometheus.GaugeValue, *dev.UptimeSeconds, site, dev.Name, dev.Model, dev.DeviceType)
		}
		if dev.ActiveClients != nil {
			ch <- prometheus.MustNewConstMetric(c.deviceClientsDesc, prometheus.GaugeValue, float64(*dev.ActiveClients), site, dev.Name, dev.Model, dev.DeviceType)
		}
		if dev.SatisfactionPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.deviceSatisfyDesc, prometheus.GaugeValue, *dev.SatisfactionPercent, site, dev.Name, dev.Model, dev.DeviceType)
		}
	}

	// Connected clients (per-device RF/link health + aggregate byte counters)
	seenClients := make(map[string]struct{}, len(summary.Clients))
	for _, cli := range summary.Clients {
		if cli.MAC == "" {
			continue
		}
		if _, exists := seenClients[cli.MAC]; exists {
			continue
		}
		seenClients[cli.MAC] = struct{}{}

		conn := "wifi"
		portStr := ""
		if cli.IsWired {
			conn = "wired"
			if cli.SwitchPort != nil {
				portStr = strconv.FormatUint(uint64(*cli.SwitchPort), 10)
			}
		}

		ch <- prometheus.MustNewConstMetric(c.clientConnectedDesc, prometheus.GaugeValue, 1.0, site, cli.MAC, cli.Name, conn, cli.Band, cli.SSID, portStr)
		if cli.DownloadBytes != nil {
			ch <- prometheus.MustNewConstMetric(c.clientDownBytesDesc, prometheus.CounterValue, float64(*cli.DownloadBytes), site, cli.MAC, cli.Name, conn)
		}
		if cli.UploadBytes != nil {
			ch <- prometheus.MustNewConstMetric(c.clientUpBytesDesc, prometheus.CounterValue, float64(*cli.UploadBytes), site, cli.MAC, cli.Name, conn)
		}
		if cli.UptimeSeconds != nil {
			ch <- prometheus.MustNewConstMetric(c.clientUptimeDesc, prometheus.GaugeValue, *cli.UptimeSeconds, site, cli.MAC, cli.Name, conn)
		}
		if cli.Anomalies != nil {
			ch <- prometheus.MustNewConstMetric(c.clientAnomaliesDesc, prometheus.GaugeValue, float64(*cli.Anomalies), site, cli.MAC, cli.Name, conn)
		}

		if cli.IsWired {
			if cli.WiredSpeedMegabits != nil {
				ch <- prometheus.MustNewConstMetric(c.clientWiredSpeedDesc, prometheus.GaugeValue, *cli.WiredSpeedMegabits, site, cli.MAC, cli.Name, portStr)
			}
			continue
		}

		if cli.SignalDBM != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiSignalDesc, prometheus.GaugeValue, *cli.SignalDBM, site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.SNRDB != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiSNRDesc, prometheus.GaugeValue, *cli.SNRDB, site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.TxRateMegabits != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiTxRateDesc, prometheus.GaugeValue, *cli.TxRateMegabits, site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.RxRateMegabits != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiRxRateDesc, prometheus.GaugeValue, *cli.RxRateMegabits, site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.TxRetriesPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiRetriesDesc, prometheus.GaugeValue, *cli.TxRetriesPercent, site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.TxRetries != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiTxRetriesDesc, prometheus.CounterValue, float64(*cli.TxRetries), site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.TxAttempts != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiAttDesc, prometheus.CounterValue, float64(*cli.TxAttempts), site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.NSS != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiNSSDesc, prometheus.GaugeValue, float64(*cli.NSS), site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.TxMCS != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiMCSDesc, prometheus.GaugeValue, float64(*cli.TxMCS), site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.ChannelWidthMegahertz != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiWidthDesc, prometheus.GaugeValue, float64(*cli.ChannelWidthMegahertz), site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
		if cli.SatisfactionPercent != nil {
			ch <- prometheus.MustNewConstMetric(c.clientWifiSatisfyDesc, prometheus.GaugeValue, *cli.SatisfactionPercent, site, cli.MAC, cli.Name, cli.Band, cli.SSID)
		}
	}

	// Settled 5-minute per-device WAN (internet) byte buckets, stamped at bucket close.
	if bucket := summary.WanTrafficBucket; bucket != nil && !bucket.BucketEnd.IsZero() {
		seenWanClients := make(map[string]struct{}, len(bucket.Clients))
		for _, cli := range bucket.Clients {
			if cli.MAC == "" {
				continue
			}
			if _, exists := seenWanClients[cli.MAC]; exists {
				continue
			}
			seenWanClients[cli.MAC] = struct{}{}
			conn := "wifi"
			if cli.IsWired {
				conn = "wired"
			}
			ch <- prometheus.NewMetricWithTimestamp(
				bucket.BucketEnd,
				prometheus.MustNewConstMetric(c.clientWanDown5mDesc, prometheus.GaugeValue, float64(cli.DownloadBytes), site, cli.MAC, cli.Name, conn),
			)
			ch <- prometheus.NewMetricWithTimestamp(
				bucket.BucketEnd,
				prometheus.MustNewConstMetric(c.clientWanUp5mDesc, prometheus.GaugeValue, float64(cli.UploadBytes), site, cli.MAC, cli.Name, conn),
			)
		}
	}
}

func boolFloat(v bool) float64 {
	if v {
		return 1.0
	}
	return 0.0
}
