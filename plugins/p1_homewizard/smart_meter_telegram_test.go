package p1_homewizard

import (
	"testing"
	"time"
)

func TestParseTelegramParsesDutchSummerTimestamp(t *testing.T) {
	metrics, ok := ParseTelegram("0-0:1.0.0(260617143002S)\n1-0:1.7.0(00.327*kW)\n1-0:2.7.0(00.000*kW)")
	if !ok {
		t.Fatal("ParseTelegram returned ok=false")
	}
	if metrics.Timestamp == nil {
		t.Fatal("Timestamp is nil")
	}
	if got, want := metrics.Timestamp.UTC().Format(time.RFC3339), "2026-06-17T12:30:02Z"; got != want {
		t.Fatalf("Timestamp UTC = %s, want %s", got, want)
	}
}

func TestParseTelegramParsesDutchWinterTimestamp(t *testing.T) {
	metrics, ok := ParseTelegram("0-0:1.0.0(260117143002W)\n1-0:1.7.0(00.327*kW)\n1-0:2.7.0(00.000*kW)")
	if !ok {
		t.Fatal("ParseTelegram returned ok=false")
	}
	if metrics.Timestamp == nil {
		t.Fatal("Timestamp is nil")
	}
	if got, want := metrics.Timestamp.UTC().Format(time.RFC3339), "2026-01-17T13:30:02Z"; got != want {
		t.Fatalf("Timestamp UTC = %s, want %s", got, want)
	}
}

// The first two failures are the example in the DSMR P1 companion standard.
func TestParseTelegramParsesPowerFailureEventLog(t *testing.T) {
	metrics, ok := ParseTelegram("1-0:99.97.0(3)(0-0:96.7.19)(101208152415W)(0000000240*s)(101208151004W)(0000000301*s)(260601120000S)(0000000600*s)\n")
	if !ok {
		t.Fatal("ParseTelegram returned ok=false")
	}
	want := []PowerFailureEvent{
		{time.Date(2010, 12, 8, 14, 24, 15, 0, time.UTC), 240},
		{time.Date(2010, 12, 8, 14, 10, 4, 0, time.UTC), 301},
		{time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC), 600},
	}
	if len(metrics.PowerFailureEvents) != len(want) {
		t.Fatalf("read %d failures, want %d", len(metrics.PowerFailureEvents), len(want))
	}
	for i, got := range metrics.PowerFailureEvents {
		if !got.RestoredAt.Equal(want[i].RestoredAt) || got.DurationSeconds != want[i].DurationSeconds {
			t.Errorf("failure %d = %v, want %v", i, got, want[i])
		}
	}
}

// 02:30 happens twice on the night the clocks go back. The letter says which one.
func TestParseTelegramKeepsTheRepeatedHourApart(t *testing.T) {
	for telegram, want := range map[string]time.Time{
		"0-0:1.0.0(261025023000S)": time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC),
		"0-0:1.0.0(261025023000W)": time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC),
	} {
		metrics, ok := ParseTelegram(telegram)
		if !ok || !metrics.Timestamp.Equal(want) {
			t.Errorf("%s = %v, want %s", telegram, metrics.Timestamp, want)
		}
	}
}
