package weheat

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	weheatv1 "github.com/joshp123/gohome/proto/gen/plugins/weheat/v1"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func TestScrapeDropsUnavailableReadings(t *testing.T) {
	phase := "complete"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/third_party/api/v1/") {
			t.Errorf("wrong API path: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/heat-pumps"):
			if phase == "discovery failure" {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `{"data":[{"id":"test-pump"}]}`)
		case strings.HasSuffix(r.URL.Path, "/logs/latest"):
			if phase == "read failure" {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			timestamp := time.Now()
			if phase == "stale" {
				timestamp = timestamp.Add(-time.Hour)
			}
			fields := `,"cmMassPowerIn":442`
			if phase == "missing" {
				fields = ""
			}
			room := `"tRoom":20.9,"tRoomTarget":22`
			if phase == "no thermostat" {
				room = `"tRoom":-1,"tRoomTarget":-1`
			}
			fmt.Fprintf(w, `{"timestamp":%q,%s%s}`, timestamp.UTC().Format(time.RFC3339Nano), room, fields)
		case strings.HasSuffix(r.URL.Path, "/total"):
			fmt.Fprint(w, `{"totalEInHeating":10}`)
		default:
			fmt.Fprintf(w, `[{"timeBucket":%q,"averagePowerEInHeating":0.4}]`, time.Now().UTC().Format(time.RFC3339Nano))
		}
	}))
	defer server.Close()
	client := &Client{baseURL: server.URL + "/third_party", httpClient: server.Client()}
	c := NewMetricsCollector(client)
	expireCache := func() {
		c.pumpsReadAt = time.Time{}
		clear(c.latestLogs.reads)
	}
	registry := prometheus.NewRegistry()
	registry.MustRegister(c)
	gather := func() map[string]float64 {
		t.Helper()
		families, err := registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		values := map[string]float64{}
		for _, f := range families {
			for _, m := range f.Metric {
				values[f.GetName()] = m.GetGauge().GetValue()
			}
		}
		return values
	}
	initial := gather()
	if initial["gohome_weheat_log_cm_mass_power_in"] != 442 {
		t.Fatal("initial power missing")
	}
	if _, ok := initial["gohome_weheat_energy_log_total_ein_heating"]; ok {
		t.Fatal("missing energy field exported as zero")
	}
	if _, ok := initial["gohome_weheat_log_interval"]; ok {
		t.Fatal("missing interval exported as zero")
	}
	cached := c.latestLogs.reads["test-pump"]
	cached.readAt = cached.readAt.Add(-5 * time.Second)
	c.latestLogs.reads["test-pump"] = cached
	if got := gather()["gohome_weheat_last_success_timestamp_seconds"]; got != float64(cached.readAt.Unix()) {
		t.Fatalf("last success on a cached scrape = %v, want the time of the read %v", got, cached.readAt.Unix())
	}
	phase = "no thermostat"
	expireCache()
	noThermostat := gather()
	if _, ok := noThermostat["gohome_weheat_log_t_room"]; ok {
		t.Fatal("thermostat's no-reading -1 exported as a room temperature")
	}
	if _, ok := noThermostat["gohome_weheat_log_t_room_target"]; ok {
		t.Fatal("thermostat's no-reading -1 exported as a room target")
	}
	if noThermostat["gohome_weheat_log_cm_mass_power_in"] != 442 {
		t.Fatal("other readings dropped with the thermostat's")
	}
	telemetry, err := (&service{client: client}).GetLatestTelemetry(t.Context(), &weheatv1.GetLatestTelemetryRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if room := telemetry.Telemetry; room.RoomCelsius != nil || room.RoomTargetCelsius != nil || room.GetElectricityInWatts() != 442 {
		t.Fatalf("telemetry while the thermostat has no reading: %v", room)
	}
	for _, next := range []string{"missing", "read failure", "stale", "discovery failure"} {
		phase = next
		expireCache()
		values := gather()
		if _, ok := values["gohome_weheat_log_cm_mass_power_in"]; ok {
			t.Fatalf("%s retained power", phase)
		}
		if phase != "missing" {
			if _, ok := values["gohome_weheat_log_t_room"]; ok {
				t.Fatalf("%s retained temperature", phase)
			}
			if values["gohome_weheat_scrape_success"] != 0 {
				t.Fatal("failed read reports success")
			}
		}
		// A scrape during the retry interval must not revive an earlier observation.
		values = gather()
		if _, ok := values["gohome_weheat_log_cm_mass_power_in"]; ok {
			t.Fatalf("%s revived cached power", phase)
		}
	}
}

func TestReadingsKeepTheirStoredNamesAndMeaning(t *testing.T) {
	lastCooling := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	iu, idle, flow, power := 12.5, 255, 38, 0.4
	values := map[string]float64{}
	ch := make(chan prometheus.Metric, 200)
	labels := []string{"id", "serial", "name", "model"}
	emitLatestLog(ch, &latestLog{LastCoolingTime: &lastCooling, DHWFlow: &idle, CentralHeatingFlow: &flow}, labels)
	emitEnergyLog(ch, &energyLog{TotalEInIUHeating: &iu, AveragePowerEInDHWDefrost: &power}, labels)
	close(ch)
	for metric := range ch {
		var sample dto.Metric
		if err := metric.Write(&sample); err != nil {
			t.Fatal(err)
		}
		name := strings.Split(metric.Desc().String(), `"`)[1]
		values[name] = sample.Gauge.GetValue()
	}
	want := map[string]float64{
		"gohome_weheat_log_last_cooling_time_timestamp_seconds":  float64(lastCooling.Unix()),
		"gohome_weheat_log_central_heating_flow":                 38, // an idle pump's 255 is left out
		"gohome_weheat_energy_log_total_ein_iuheating":           12.5,
		"gohome_weheat_energy_log_average_power_ein_dhw_defrost": 0.4,
	}
	if !maps.Equal(values, want) {
		t.Fatalf("got %v, want %v", values, want)
	}
}

func TestLogHistoryKeepsEveryVendorField(t *testing.T) {
	const entry = `{"timeBucket":"2026-11-07T00:00:00Z","dhwTargetTemperatureAverage":48.5,"tRoomMin":-1}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/third_party/api/v1/heat-pumps/example/logs" || r.URL.Query().Get("interval") != "Hour" {
			t.Errorf("requested %s", r.URL)
		}
		fmt.Fprintf(w, "[%s]", entry)
	}))
	defer server.Close()
	client := &Client{baseURL: server.URL + "/third_party", httpClient: server.Client()}
	views, err := (&service{client: client}).GetLogViews(t.Context(), &weheatv1.GetLogViewsRequest{HeatPumpId: "example", Query: &weheatv1.HistoryQuery{Interval: "Hour"}})
	if err != nil || len(views.Json) != 1 || views.Json[0] != entry {
		t.Fatalf("history = %v, %v", views, err)
	}
}
