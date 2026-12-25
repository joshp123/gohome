package growatt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPlantLivePowerUsesPlantDevice(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/device/list":
			if r.Method != http.MethodGet || r.URL.Query().Get("plant_id") != "42" {
				t.Fatalf("bad device list request: %s %s", r.Method, r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"error_code":0,"data":{"count":1,"devices":[{"device_sn":"MIN123","type":7}]}}`))
		case "/v4/new-api/queryLastData":
			if r.Method != http.MethodPost || r.URL.Query().Get("deviceType") != "min" {
				t.Fatalf("bad last-data request: %s %s", r.Method, r.URL.RawQuery)
			}
			if serial := r.URL.Query().Get("deviceSn"); serial != "MIN123" {
				t.Fatalf("bad deviceSn %q", serial)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"min":[{"pac":"2545","time":"2026-06-19 18:23:41"}]}}`))
		default:
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()

	client := &Client{baseURL: server.URL + "/", token: "test-token", http: server.Client()}

	reading, err := client.plantInverterReading(context.Background(), 42, "GMT+2")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 6, 19, 16, 23, 41, 0, time.UTC)
	if reading.outputWatts != 2545 || !reading.readAt.Equal(want) {
		t.Fatalf("read %v W at %s, want 2545 W at %s", reading.outputWatts, reading.readAt, want)
	}
}

// A total that Growatt leaves out must not be stored as 0 kWh.
func TestMissingEnergyTotalStaysAbsent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(map[string]string{
			"/v1/plant/data":            `{"error_code":0,"data":{"today_energy":"0","yearly_energy":null,"total_energy":"12.5","timezone":"GMT+5:30"}}`,
			"/v1/device/list":           `{"error_code":0,"data":{"count":1,"devices":[{"device_sn":"MIN123","type":7}]}}`,
			"/v4/new-api/queryLastData": `{"code":0,"data":{"min":[{"pac":0,"time":"2026-06-19 18:23:41"}]}}`,
		}[r.URL.Path]))
	}))
	defer server.Close()
	client := &Client{baseURL: server.URL + "/", http: server.Client()}
	energy, err := client.EnergyOverview(context.Background(), 42)
	if err != nil {
		t.Fatal(err)
	}
	if energy.TodayEnergyKWh == nil || *energy.TodayEnergyKWh != 0 || energy.TotalEnergyKWh == nil || *energy.TotalEnergyKWh != 12.5 {
		t.Fatalf("lost a total: %+v", energy)
	}
	if energy.MonthlyEnergyKWh != nil || energy.YearlyEnergyKWh != nil {
		t.Fatalf("invented a total: %+v", energy)
	}
	if want := time.Date(2026, 6, 19, 12, 53, 41, 0, time.UTC); !energy.Inverter.readAt.Equal(want) {
		t.Fatalf("read at %s, want %s", energy.Inverter.readAt, want)
	}
}

func TestResolvePlantUsesCachedConfiguredPlant(t *testing.T) {
	id := int64(42)
	client := &Client{
		plantID:    id,
		plantCache: []Plant{{ID: id, Name: "Plant", Status: 1}},
	}

	plant, err := client.ResolvePlant(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if plant.ID != id || plant.Name != "Plant" {
		t.Fatalf("plant = %+v", plant)
	}
}
