package tado

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/joshp123/gohome/internal/oauth"
	"github.com/prometheus/client_golang/prometheus"
)

func TestCollectorExportsExistingResponsesWithoutExtraCalls(t *testing.T) {
	phase := "complete"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"access_token":"test","refresh_token":"test","expires_in":3600,"token_type":"Bearer"}`))
			return
		}
		calls++
		if r.Method != "GET" {
			t.Errorf("unexpected source write")
		}
		if phase == "failed" {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/homes/1/zones":
			if phase == "missing" {
				w.Write([]byte(`[{"id":2,"name":"Room","devices":[]}]`))
				return
			}
			w.Write([]byte(`[{"id":2,"name":"Room","devices":[{"serialNo":"example","deviceType":"VA02","connectionState":{"value":false,"timestamp":"2026-11-08T12:00:00Z"},"mountingState":{"value":"CALIBRATED","timestamp":"2026-11-08T12:00:00Z"},"childLockEnabled":false,"inPairingMode":false}]}]`))
		case "/homes/1/zoneStates":
			if phase == "active" {
				w.Write([]byte(`{"zoneStates":{"2":{"overlayType":"MANUAL","overlay":{"termination":{"type":"TIMER","remainingTimeInSeconds":120,"projectedExpiry":"2026-11-08T12:02:00Z"}},"openWindow":{"remainingTimeInSeconds":30,"detectedTime":"2026-11-08T12:00:00Z","expiry":"2026-11-08T12:00:30Z"}}}}`))
				return
			}

			if phase == "missing" {
				w.Write([]byte(`{"zoneStates":{"2":{"setting":{"power":"ON"}}}}`))
				return
			}
			w.Write([]byte(`{"zoneStates":{"2":{"tadoMode":"HOME","link":{"state":"ONLINE"},"openWindow":null,"overlayType":null,"runningOfflineSchedule":false,"geolocationOverride":false,"setting":{"power":"ON"},"activityDataPoints":{"heatingPower":{"percentage":0,"timestamp":"2026-11-08T12:00:00Z"}}}}}`))
		case "/homes/1/weather":
			if phase == "missing" {
				w.Write([]byte(`{}`))
				return
			}
			w.Write([]byte(`{"weatherState":{"value":"CLOUDY","timestamp":"2026-11-08T12:00:00Z"}}`))
		default:
			t.Errorf("unexpected new endpoint %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	if err := oauth.WriteState(path, oauth.State{SchemaVersion: oauth.SchemaVersion, ClientID: "test", ClientSecret: "test", RefreshToken: "test", Scope: "offline_access"}); err != nil {
		t.Fatal(err)
	}
	homeID := 1
	client, err := NewClientWithStore(Config{BaseURL: server.URL, BootstrapFile: path, HomeID: &homeID}, oauth.Declaration{Provider: "tado", TokenURL: server.URL + "/token", Scope: "offline_access", StatePath: path}, &memoryBlobStore{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client.oauth.Start(ctx)
	registry := prometheus.NewRegistry()
	registry.MustRegister(NewMetricsCollector(client))
	for _, stage := range []string{"complete", "active", "missing", "failed", "complete"} {
		phase = stage
		calls = 0
		families, err := registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		values := map[string]float64{}
		for _, family := range families {
			values[family.GetName()] = family.Metric[0].Gauge.GetValue()
		}
		if stage == "complete" {
			for name, want := range map[string]float64{"zone_presence": 1, "zone_connection_state": 1, "zone_overlay_type": 1, "override_active_bool": 0, "zone_open_window_detected": 0, "device_connected": 0, "device_child_lock_enabled": 0, "weather_state": 1, "heating_power_percent": 0, "heating_active_bool": 0} {
				value, ok := values["gohome_tado_"+name]
				if !ok || value != want {
					t.Errorf("%s got %v present=%v want %v", name, value, ok, want)
				}
			}
		} else if stage == "active" {
			for name, want := range map[string]float64{"zone_open_window_detected": 1, "zone_open_window_remaining_seconds": 30, "override_active_bool": 1, "zone_overlay_remaining_seconds": 120, "zone_overlay_termination": 1} {
				if value, ok := values["gohome_tado_"+name]; !ok || value != want {
					t.Errorf("active %s got=%v exists=%v", name, value, ok)
				}
			}
		} else {
			for name := range values {
				if name != "gohome_tado_scrape_success" && name != "gohome_tado_last_success_timestamp_seconds" && name != "gohome_tado_power_on_bool" {
					t.Errorf("%s retained absent reading %s", stage, name)
				}
			}
		}
		wantCalls := 3
		if stage == "failed" {
			wantCalls = 1
		}
		if calls != wantCalls {
			t.Errorf("calls=%d want=%d", calls, wantCalls)
		}
	}
}
