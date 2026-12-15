# UniFi Network Plugin

Read-only network telemetry from a local UniFi OS / Network controller. Supports local-only View-Only (`Viewer`) session-cookie authentication (`credentials_file`, preferred) or `X-API-KEY` (`api_key_file`), with optional leaf TLS certificate SHA-256 pinning (`tls_cert_sha256`).

## Capabilities

- Orthogonal LAN, Wi-Fi, WAN, and router hardware telemetry.
- Zero sites, domains, destinations, DNS query logs, or DPI categories exported.
- Uses verified 64-bit hardware switch and Wi-Fi VAP byte counters (avoiding swapped UDM switch packet counters and L3-only bridge counters).
- One-shot historical speedtest backfill via `gohome backfill unifi`.

## Limits

- Strictly read-only. Never mutates controller configuration, never triggers speedtests, and never disconnects clients.
- On UniFi OS 6.0+, Network API keys require Owner/Super Admin; use a local-only Viewer account via `credentials_file` for true read-only access.

## RPCs

- `gohome.plugins.unifi.v1.UniFiService/GetSiteSummary`: returns controller identity, LAN switch ports and DHCP pools, Wi-Fi radios, VAPs, and per-band RF client summaries, WAN counters and latest speedtest, and adopted device hardware telemetry.
- `gohome.plugins.unifi.v1.UniFiService/GetSpeedtestHistory`: returns stored historical WAN speedtest runs from the controller.

## Metrics

Orthogonal infrastructure and per-device metrics (zero domains, URLs, destinations, DNS query logs, or DPI categories):

- LAN:
  - `gohome_unifi_lan_clients_active{site}`
  - `gohome_unifi_lan_port_up{site,device,port}`
  - `gohome_unifi_lan_port_speed_megabits_per_second{site,device,port}`
  - `gohome_unifi_lan_port_rx_bytes_total{site,device,port}`
  - `gohome_unifi_lan_port_tx_bytes_total{site,device,port}`
  - `gohome_unifi_lan_port_rx_dropped_total{site,device,port}`
  - `gohome_unifi_lan_port_tx_dropped_total{site,device,port}`
  - `gohome_unifi_lan_port_rx_errors_total{site,device,port}`
  - `gohome_unifi_lan_port_tx_errors_total{site,device,port}`
  - `gohome_unifi_lan_dhcp_leases_active{site,network}`
  - `gohome_unifi_lan_dhcp_leases_max{site,network}`
- Wi-Fi:
  - `gohome_unifi_wifi_clients_active{site}`
  - `gohome_unifi_wifi_radio_channel{site,device,band}`
  - `gohome_unifi_wifi_radio_channel_width_megahertz{site,device,band}`
  - `gohome_unifi_wifi_radio_tx_power_dbm{site,device,band}`
  - `gohome_unifi_wifi_radio_channel_utilization_percent{site,device,band,component="total|self_tx|self_rx|interference"}`
  - `gohome_unifi_wifi_radio_tx_retries_percent{site,device,band}`
  - `gohome_unifi_wifi_radio_clients_active{site,device,band}`
  - `gohome_unifi_wifi_vap_rx_bytes_total{site,device,band,ssid}`
  - `gohome_unifi_wifi_vap_tx_bytes_total{site,device,band,ssid}`
  - `gohome_unifi_wifi_vap_tx_attempts_total{site,device,band,ssid}`
  - `gohome_unifi_wifi_vap_tx_retries_total{site,device,band,ssid}`
  - `gohome_unifi_wifi_vap_tx_dropped_total{site,device,band,ssid}`
  - `gohome_unifi_wifi_vap_rx_dropped_total{site,device,band,ssid}`
  - `gohome_unifi_wifi_vap_clients_active{site,device,band,ssid}`
  - `gohome_unifi_wifi_vap_avg_client_signal_dbm{site,device,band,ssid}`
  - `gohome_unifi_wifi_vap_satisfaction_percent{site,device,band,ssid}`
  - `gohome_unifi_wifi_clients_weak_signal{site,band}`
  - `gohome_unifi_wifi_client_signal_min_dbm{site,band}`
  - `gohome_unifi_wifi_client_anomalies{site,band}`
- WAN:
  - `gohome_unifi_wan_up{site,device}`
  - `gohome_unifi_wan_link_speed_megabits_per_second{site,device}`
  - `gohome_unifi_wan_rx_bytes_total{site,device}`
  - `gohome_unifi_wan_tx_bytes_total{site,device}`
  - `gohome_unifi_wan_rx_errors_total{site,device}`
  - `gohome_unifi_wan_tx_errors_total{site,device}`
  - `gohome_unifi_wan_uptime_seconds{site}`
  - `gohome_unifi_wan_speedtest_download_megabits_per_second{site}`
  - `gohome_unifi_wan_speedtest_upload_megabits_per_second{site}`
  - `gohome_unifi_wan_speedtest_latency_milliseconds{site}`
  - `gohome_unifi_wan_speedtest_last_run_timestamp_seconds{site}`
- Router / adopted devices:
  - `gohome_unifi_device_up{site,device,model,type}`
  - `gohome_unifi_device_cpu_percent{site,device,model,type}`
  - `gohome_unifi_device_memory_percent{site,device,model,type}`
  - `gohome_unifi_device_load_average{site,device,model,type,window="1m|5m|15m"}`
  - `gohome_unifi_device_temperature_celsius{site,device,model,type,sensor}`
  - `gohome_unifi_device_uptime_seconds{site,device,model,type}`
  - `gohome_unifi_device_clients{site,device,model,type}`
  - `gohome_unifi_device_satisfaction_percent{site,device,model,type}`
- Connected clients (per-device RF/link health + monotonic client-perspective traffic bytes):
  - `gohome_unifi_client_connected{site,mac,client,connection,band,ssid,port}`
  - `gohome_unifi_client_download_bytes_total{site,mac,client,connection}` (router TX -> client download)
  - `gohome_unifi_client_upload_bytes_total{site,mac,client,connection}` (router RX <- client upload)
  - `gohome_unifi_client_uptime_seconds{site,mac,client,connection}`
  - `gohome_unifi_client_anomalies{site,mac,client,connection}`
  - `gohome_unifi_client_wired_speed_megabits_per_second{site,mac,client,port}`
  - `gohome_unifi_client_wifi_signal_dbm{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wifi_snr_db{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wifi_tx_rate_megabits_per_second{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wifi_rx_rate_megabits_per_second{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wifi_tx_retries_percent{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wifi_tx_retries_total{site,mac,client,band,ssid}` (raw monotonic counter merged from `stat/sta`)
  - `gohome_unifi_client_wifi_tx_attempts_total{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wifi_nss{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wifi_tx_mcs{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wifi_channel_width_megahertz{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wifi_satisfaction_percent{site,mac,client,band,ssid}`
  - `gohome_unifi_client_wan_download_bytes_total{site,mac,client,connection}` (live download bytes since collection began)
  - `gohome_unifi_client_wan_upload_bytes_total{site,mac,client,connection}` (live upload bytes since collection began)
  - Use the same rate window as for total client traffic. UniFi updates the current five-minute interval in place. The collector adds only increases, rechecks the previous interval for late bytes and starts from zero on restart. App and category fields are discarded during decoding.
- Scraper health:
  - `gohome_unifi_scrape_success`
  - `gohome_unifi_last_success_timestamp_seconds`
