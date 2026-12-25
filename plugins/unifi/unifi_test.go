package unifi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	unifiv1 "github.com/joshp123/gohome/proto/gen/plugins/unifi/v1"
	"github.com/prometheus/client_golang/prometheus"
)

func writeTempSecret(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp secret: %v", err)
	}
	return path
}

func TestClientSessionAuthPinnedTLSAndOrthogonalTelemetry(t *testing.T) {
	var loginCount atomic.Int32
	var expiredOnce atomic.Bool
	var trafficHits atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/login":
			var body struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Username != "viewer" || body.Password != "s3cret" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			loginCount.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "TOKEN", Value: "tok-valid", Path: "/"})
			w.Header().Set("X-CSRF-Token", "csrf-123")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		case "/api/system":
			if !hasValidCookie(r) {
				http.Error(w, "unauth", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"name":"ExampleGateway","hardware":{"shortname":"UDM"}}`))
			return
		case "/proxy/network/api/s/default/stat/health":
			if !hasValidCookie(r) {
				http.Error(w, "unauth", http.StatusUnauthorized)
				return
			}
			// Simulate one expired session mid-scrape to verify single re-login retry.
			if expiredOnce.CompareAndSwap(false, true) {
				http.Error(w, "expired", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"subsystem":"wan","status":"ok","isp_name":"ExampleISP","asn":64512,"uptime_stats":{"WAN":{"uptime":86400}}}]}`))
			return
		case "/proxy/network/api/s/default/stat/device":
			if !hasValidCookie(r) {
				http.Error(w, "unauth", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"data":[{
				"name":"ExampleGateway","model":"UDM","type":"udm","version":"6.0.19","state":1,"uptime":86400,"num_sta":12,"satisfaction":99,
				"system-stats":{"cpu":"12.5","mem":"78.2"},
				"sys_stats":{"loadavg_1":"0.40","loadavg_5":"0.55","loadavg_15":"0.60"},
				"temperatures":[{"name":"Local","type":"board","value":61.5},{"name":"CPU","type":"cpu","value":58.0}],
				"port_table":[
					{"port_idx":1,"name":"Port 1","ifname":"eth0","network_name":"lan","is_uplink":false,"up":true,"speed":1000,"full_duplex":true,"rx_bytes":1000,"tx_bytes":2000,"rx_dropped":1,"tx_dropped":0,"rx_errors":0,"tx_errors":0},
					{"port_idx":5,"name":"Port 5","ifname":"eth4","network_name":"wan","is_uplink":true,"up":true,"speed":1000,"full_duplex":true,"rx_bytes":50000,"tx_bytes":10000}
				],
				"network_table":[{"name":"Default","up":true,"active_dhcp_lease_count":10}],
				"radio_table":[{"name":"rai0","radio":"na","channel":"100","ht":"80","tx_power":"20"}],
				"radio_table_stats":[{"name":"rai0","radio":"na","channel":40,"tx_power":20,"cu_total":24,"cu_self_tx":12,"cu_self_rx":5,"cu_interf":3,"tx_retries_pct":3.2,"num_sta":6}],
				"vap_table":[{"name":"rai0","radio":"na","essid":"Example5G","up":true,"state":"RUN","rx_bytes":9000,"tx_bytes":8000,"wifi_tx_attempts":500,"tx_retries":15,"tx_dropped":8614502001,"wifi_tx_dropped":42,"rx_dropped":3,"num_sta":6,"avg_client_signal":-62,"satisfaction":98}],
				"wan1":{"up":true,"speed":1000,"rx_bytes":50000,"tx_bytes":10000,"rx_errors":0,"tx_errors":0},
				"speedtest-status":{"rundate":1797224326,"latency":6.0,"xput_download":915.0,"xput_upload":760.0,"server":{"city":"Amsterdam","country":"NL"}}
			}]}`))
			return
		case "/proxy/network/v2/api/site/default/clients/active":
			_, _ = w.Write([]byte(`[
				{"mac":"00:11:22:33:44:01","display_name":"fsociety-nas","is_wired":true,"sw_port":2,"wired_rate_mbps":1000,"uptime":3600,"rx_bytes":10000,"tx_bytes":40000,"anomalies":0},
				{"mac":"00:11:22:33:44:02","display_name":"Workstation","is_wired":false,"radio":"na","essid":"Example5G","signal":-60,"rssi":36,"tx_rate":866000,"rx_rate":780000,"wifi_tx_retries_percentage":1.5,"wifi_tx_attempts":250,"mimo":"MIMO_2","tx_mcs_index":9,"channel_width":80,"wifi_experience_score":99,"uptime":1200,"rx_bytes":500,"tx_bytes":2500,"anomalies":0},
				{"mac":"00:11:22:33:44:03","display_name":"Workstation","is_wired":false,"radio":"na","essid":"Example5G","signal":-80,"rssi":16,"tx_rate":234000,"rx_rate":292000,"wifi_tx_retries_percentage":22.3,"wifi_tx_attempts":400,"mimo":"MIMO_1","tx_mcs_index":5,"channel_width":80,"wifi_experience_score":95,"uptime":600,"rx_bytes":900,"tx_bytes":3200,"anomalies":2}
			]`))
			return
		case "/proxy/network/api/s/default/stat/sta":
			_, _ = w.Write([]byte(`{"data":[
				{"mac":"00:11:22:33:44:01","name":"fsociety-nas","is_wired":true,"sw_port":2,"wired_rate_mbps":1000,"wired-rx_bytes":10000,"wired-tx_bytes":40000},
				{"mac":"00:11:22:33:44:02","hostname":"Workstation","is_wired":false,"radio":"na","essid":"Example5G","signal":-60,"rssi":36,"tx_rate":866000,"rx_rate":780000,"tx_retries":12,"anomalies":0},
				{"mac":"00:11:22:33:44:03","hostname":"Workstation","is_wired":false,"radio":"na","essid":"Example5G","signal":-80,"rssi":16,"tx_rate":234000,"rx_rate":292000,"tx_retries":95,"anomalies":2}
			]}`))
			return
		case "/proxy/network/v2/api/site/default/traffic":
			hit := trafficHits.Add(1)
			start := r.URL.Query().Get("start")
			switch start {
			case "1797225000000":
				if hit > 1 {
					// One last update to the closed window, then a repeat.
					_, _ = w.Write([]byte(`{"client_usage_by_app":[{"client":{"mac":"00:11:22:33:44:01"},"usage_by_app":[{"bytes_received":17000,"bytes_transmitted":6000}]}]}`))
					return
				}
			case "1797225300000":
				_, _ = fmt.Fprintf(w, `{"client_usage_by_app":[{"client":{"mac":"00:11:22:33:44:01"},"usage_by_app":[{"bytes_received":%d,"bytes_transmitted":200}]}]}`, hit*100)
				return
			default:
				t.Errorf("unexpected traffic request %s", r.URL)
			}
			_, _ = w.Write([]byte(`{"client_usage_by_app":[
				{"client":{"mac":"00:11:22:33:44:01","name":"fsociety-nas","is_wired":true},"usage_by_app":[
					{"application":1,"category":1,"bytes_received":12000,"bytes_transmitted":4000},
					{"application":2,"category":3,"bytes_received":3000,"bytes_transmitted":1000}
				]}
			]}`))
			return
		case "/proxy/network/v2/api/site/default/lan/enriched-configuration":
			_, _ = w.Write([]byte(`[{"configuration":{"name":"Default","enabled":true},"statistics":{"dhcp_active_leases":14,"dhcp_max_leases":249}}]`))
			return
		case "/proxy/network/v2/api/site/default/speedtest":
			_, _ = w.Write([]byte(`[{"time":1797137926000,"download_mbps":900.5,"upload_mbps":740.2,"latency_ms":5.0,"city":"Amsterdam","country":"NL"}]`))
			return
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	certSum := sha256.Sum256(srv.Certificate().Raw)
	fingerprint := hex.EncodeToString(certSum[:])
	credsPath := writeTempSecret(t, "viewer:s3cret\n")

	client, err := NewClient(ClientConfig{
		BaseURL:         srv.URL,
		CredentialsFile: credsPath,
		Site:            "default",
		TLSCertSHA256:   fingerprint,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	client.nowFunc = func() time.Time { return time.Unix(1797225050, 0).UTC() }

	summary, clients, err := client.FetchSiteSummary(context.Background())
	if err != nil {
		t.Fatalf("FetchSiteSummary failed: %v", err)
	}
	if loginCount.Load() != 2 {
		t.Fatalf("expected 2 logins (initial + 401 refresh), got %d", loginCount.Load())
	}
	if summary.WiredClients != 1 || summary.WirelessClients != 2 {
		t.Fatalf("unexpected client counts: wired=%d wireless=%d", summary.WiredClients, summary.WirelessClients)
	}
	if len(summary.LanPorts) != 1 || summary.LanPorts[0].PortIndex != 1 {
		t.Fatalf("expected only non-uplink LAN port 1, got %v", summary.LanPorts)
	}
	if len(summary.LanSubnets) != 1 || summary.LanSubnets[0].DhcpLeasesActive == nil || *summary.LanSubnets[0].DhcpLeasesActive != 14 {
		t.Fatalf("expected enriched DHCP active leases=14, got %v", summary.LanSubnets)
	}
	if len(summary.WifiRadios) != 1 || summary.WifiRadios[0].Channel == nil || *summary.WifiRadios[0].Channel != 40 {
		t.Fatalf("expected actual radio channel 40 (not configured 100), got %v", summary.WifiRadios)
	}
	if len(summary.WifiVaps) != 1 || summary.WifiVaps[0].TxDropped == nil || *summary.WifiVaps[0].TxDropped != 42 {
		t.Fatalf("expected wifi_tx_dropped=42 (not bogus tx_dropped), got %v", summary.WifiVaps)
	}
	if len(summary.WifiBandSummaries) != 1 || summary.WifiBandSummaries[0].WeakSignalClients != 1 || summary.WifiBandSummaries[0].Anomalies != 2 {
		t.Fatalf("unexpected wifi band summary: %v", summary.WifiBandSummaries)
	}
	if len(clients) != 3 {
		t.Fatalf("expected 3 per-device clients, got %d", len(clients))
	}
	if clients[0].Name != "fsociety-nas" || clients[0].DownloadBytes == nil || *clients[0].DownloadBytes != 40000 || clients[0].UploadBytes == nil || *clients[0].UploadBytes != 10000 {
		t.Fatalf("unexpected wired client bytes/direction: %v", clients[0])
	}
	if clients[1].Name != "Workstation 44:02" || clients[2].Name != "Workstation 44:03" {
		t.Fatalf("expected duplicate client names to be disambiguated by MAC suffix, got %q and %q", clients[1].Name, clients[2].Name)
	}
	if clients[1].TxRateMegabits == nil || *clients[1].TxRateMegabits != 866.0 || clients[1].NSS == nil || *clients[1].NSS != 2 {
		t.Fatalf("unexpected wireless PHY parsing: %v", clients[1])
	}
	if clients[1].TxRetries == nil || *clients[1].TxRetries != 12 || clients[2].TxRetries == nil || *clients[2].TxRetries != 95 {
		t.Fatalf("expected raw tx_retries merged from stat/sta, got %v / %v", clients[1].TxRetries, clients[2].TxRetries)
	}
	if len(summary.Devices) != 1 || len(summary.Devices[0].Temperatures) != 2 {
		t.Fatalf("expected 2 hardware temperatures, got %v", summary.Devices)
	}
	if summary.Wan == nil || summary.Wan.LatestSpeedtest == nil || summary.Wan.LatestSpeedtest.DownloadMegabitsPerSecond != 915.0 {
		t.Fatalf("unexpected WAN speedtest: %v", summary.Wan)
	}

	// Verify Prometheus collector gathers cleanly without duplicate descriptors or panics.
	reg := prometheus.NewRegistry()
	reg.MustRegister(NewMetricsCollector(client))
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather failed: %v", err)
	}
	found := make(map[string]bool, len(families))
	for _, mf := range families {
		found[mf.GetName()] = true
	}
	for _, want := range []string{
		"gohome_unifi_lan_port_rx_bytes_total",
		"gohome_unifi_lan_dhcp_leases_active",
		"gohome_unifi_wifi_radio_channel_utilization_percent",
		"gohome_unifi_wifi_vap_tx_dropped_total",
		"gohome_unifi_wifi_clients_weak_signal",
		"gohome_unifi_wan_rx_bytes_total",
		"gohome_unifi_wan_speedtest_download_megabits_per_second",
		"gohome_unifi_device_temperature_celsius",
		"gohome_unifi_client_connected",
		"gohome_unifi_client_download_bytes_total",
		"gohome_unifi_client_upload_bytes_total",
		"gohome_unifi_client_wired_speed_megabits_per_second",
		"gohome_unifi_client_wifi_signal_dbm",
		"gohome_unifi_client_wifi_tx_rate_megabits_per_second",
		"gohome_unifi_client_wifi_tx_retries_percent",
		"gohome_unifi_client_wifi_tx_retries_total",
		"gohome_unifi_client_wifi_nss",
		"gohome_unifi_client_wifi_tx_mcs",
		"gohome_unifi_client_wifi_satisfaction_percent",
		"gohome_unifi_client_wan_download_bytes_total",
		"gohome_unifi_client_wan_upload_bytes_total",
	} {
		if !found[want] {
			t.Errorf("missing expected metric %q", want)
		}
	}
	if trafficHits.Load() != 1 {
		t.Fatalf("expected only the metrics collector to read client internet usage, got %d", trafficHits.Load())
	}

	// Read across a window boundary, including the late revision only once.
	for _, step := range []struct {
		at       int64
		down, up float64
	}{
		{1797225305, 2300, 1200},
		{1797225335, 2500, 1200},
		{1797225365, 2700, 1200},
		{1797225395, 2800, 1200},
	} {
		client.nowFunc = func() time.Time { return time.Unix(step.at, 0) }
		samples, err := reg.Gather()
		if err != nil {
			t.Fatal(err)
		}
		checked := 0
		for _, family := range samples {
			var want float64
			switch family.GetName() {
			case "gohome_unifi_client_wan_download_bytes_total":
				want = step.down
			case "gohome_unifi_client_wan_upload_bytes_total":
				want = step.up
			default:
				continue
			}
			checked++
			var sum float64
			for _, sample := range family.Metric {
				sum += sample.GetCounter().GetValue()
			}
			if sum != want || len(family.Metric) != 3 {
				t.Fatalf("%s at %d: got %v across %d clients, want %v across 3", family.GetName(), step.at, sum, len(family.Metric), want)
			}
		}
		if checked != 2 {
			t.Fatalf("missing WAN counters at %d", step.at)
		}
	}

	history, err := client.FetchSpeedtestHistory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].DownloadMegabitsPerSecond != 900.5 || history[0].RunAt.AsTime().UnixMilli() != 1797137926000 {
		t.Fatalf("speedtest history: %v", history)
	}

	// Verify wrong TLS fingerprint is rejected.
	badClient, err := NewClient(ClientConfig{
		BaseURL:         srv.URL,
		CredentialsFile: credsPath,
		TLSCertSHA256:   strings.Repeat("0", 64),
	})
	if err != nil {
		t.Fatalf("NewClient bad fingerprint: %v", err)
	}
	if _, _, err := badClient.FetchSiteSummary(context.Background()); err == nil {
		t.Fatalf("expected TLS fingerprint mismatch error, got nil")
	}
}

func hasValidCookie(r *http.Request) bool {
	c, err := r.Cookie("TOKEN")
	return err == nil && c.Value == "tok-valid"
}

// An access point also has an uplink, and may come first in the controller's list.
func TestWANComesFromTheGateway(t *testing.T) {
	summary := &unifiv1.SiteSummary{}
	populateDevicesAndInterfaces(summary, []deviceWireEntry{
		{MAC: "00:11:22:33:44:01", Model: "U6", Uplink: &uplinkWireEntry{}},
		{MAC: "00:11:22:33:44:02", Model: "U6", Uplink: &uplinkWireEntry{}},
		{MAC: "00:11:22:33:44:03", Name: "ExampleGateway", WAN1: &portWireEntry{Up: true}},
	}, nil, nil)
	if summary.Wan.GetDeviceName() != "ExampleGateway" || !summary.Wan.GetUp() {
		t.Fatalf("WAN: %v", summary.Wan)
	}
	if first, second := summary.Devices[0].Name, summary.Devices[1].Name; first != "U6 44:01" || second != "U6 44:02" {
		t.Fatalf("two unnamed access points are called %q and %q", first, second)
	}
}
