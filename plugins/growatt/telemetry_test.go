package growatt

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	v1 "github.com/joshp123/gohome/proto/gen/plugins/growatt/v1"
	"github.com/prometheus/client_golang/prometheus"
)

func TestMINResponse(t *testing.T) {
	payload, err := os.ReadFile("testdata/min.json")
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]any
	if err := json.Unmarshal(payload, &row); err != nil {
		t.Fatal(err)
	}
	reading, err := decodeInverterReading(row, "INVERTER", "GMT+2")
	if err != nil {
		t.Fatal(err)
	}
	telemetry := reading.telemetry
	if telemetry.ObservedAt != "2026-06-01T12:00:00+02:00" {
		t.Fatal(telemetry.ObservedAt)
	}
	values := map[string]float64{}
	for _, reading := range telemetry.Measurements {
		values[reading.Quantity.String()+"/"+reading.Channel] = reading.Value
	}
	for key, want := range map[string]float64{"GRID_VOLTAGE_VOLTS/1": 230, "GRID_FREQUENCY_HERTZ/": 50.01, "STRING_VOLTAGE_VOLTS/1": 300, "STRING_CURRENT_AMPERES/2": 0, "TEMPERATURE_CELSIUS/5": 35, "FAULT_WORD/0": 0} {
		if got, ok := values[key]; !ok || got != want {
			t.Fatalf("%s = %v, present %v; want %v", key, got, ok, want)
		}
	}
	for _, key := range []string{"GRID_VOLTAGE_VOLTS/2", "STRING_POWER_WATTS/3", "TEMPERATURE_CELSIUS/3"} {
		if _, ok := values[key]; ok {
			t.Fatalf("placeholder exported: %s", key)
		}
	}
	// Run the real collector against the same reading without a cloud call.
	reading.readAt = time.Now()
	collector := NewMetricsCollector(nil)
	collector.attemptedAt = time.Now()
	collector.latest = &plantReading{plant: Plant{ID: 42, Name: "Plant"}, energy: PlantEnergy{Inverter: reading}}
	registry := prometheus.NewRegistry()
	registry.MustRegister(collector)
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, family := range families {
		if family.GetName() == "gohome_growatt_inverter_grid_voltage_volts" {
			found = true
			if value := family.Metric[0].GetGauge().GetValue(); value != 230 {
				t.Fatal(value)
			}
		}
	}
	if !found {
		t.Fatal("grid voltage absent")
	}
	for _, state := range []string{"stale", "failed"} {
		if state == "stale" {
			collector.latest.energy.Inverter.readAt = time.Now().Add(-16 * time.Minute)
		} else {
			collector.latest = nil
		}
		families, err = registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, family := range families {
			if family.GetName() == "gohome_growatt_inverter_grid_voltage_volts" {
				t.Fatalf("voltage survives %s", state)
			}
		}
	}
	delete(row, "fac")
	row["ppv"] = "NaN"
	row["pac"] = nil
	reading, err = decodeInverterReading(row, "INVERTER", "GMT+2")
	if err != nil {
		t.Fatal(err)
	}
	for _, reading := range reading.telemetry.Measurements {
		if reading.Quantity == v1.InverterQuantity_GRID_FREQUENCY_HERTZ || reading.Quantity == v1.InverterQuantity_PV_POWER_WATTS || reading.Quantity == v1.InverterQuantity_OUTPUT_POWER_WATTS {
			t.Fatal("missing or invalid measurement exported", reading)
		}
	}
}

func TestGridOutageRetainsZeroVoltage(t *testing.T) {
	reading, err := decodeInverterReading(map[string]any{"time": "2026-11-08 16:30:28", "vac1": 0.0, "vpv1": 0.0, "ipv1": 0.0}, "INVERTER", "GMT+2")
	if err != nil {
		t.Fatal(err)
	}
	if len(reading.telemetry.Measurements) != 3 {
		t.Fatalf("zero measurements dropped: %v", reading.telemetry.Measurements)
	}
}
