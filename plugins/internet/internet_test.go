package internet

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
	"github.com/prometheus/client_golang/prometheus"
)

func TestProberOutageDetectionPersistenceAndMetrics(t *testing.T) {
	cfg, err := ConfigFromProto(&internetv1.InternetConfig{GatewayAddress: "192.0.2.1"})
	if err != nil {
		t.Fatalf("ConfigFromProto failed: %v", err)
	}
	cfg.StateFile = filepath.Join(t.TempDir(), "outages.json")

	var extDown atomic.Bool
	var gwDown atomic.Bool
	var nowUnix atomic.Int64
	nowUnix.Store(1797300000)

	p := newProberUnstarted(cfg)
	p.nowFn = func() time.Time { return time.Unix(nowUnix.Load(), 0).UTC() }
	p.pingFn = func(addr string, _ uint16, _ time.Duration) (time.Duration, error) {
		if addr == "192.0.2.1" {
			if gwDown.Load() {
				return 0, fmt.Errorf("gateway timeout")
			}
			return 250 * time.Microsecond, nil
		}
		if extDown.Load() {
			return 0, fmt.Errorf("external timeout")
		}
		return 3500 * time.Microsecond, nil
	}
	p.dnsFn = func(_ context.Context, _, _ string) (time.Duration, error) {
		return 15 * time.Millisecond, nil
	}
	p.httpsFn = func(_ context.Context, _ string) (time.Duration, time.Duration, int, string, error) {
		return 22 * time.Millisecond, 24 * time.Millisecond, http.StatusOK, "AMS", nil
	}

	// Healthy round
	p.runICMPRound()
	p.runDNSRound()
	p.runHTTPSRound()
	snap, _ := p.Snapshot()
	if !snap.WanUp || !snap.GatewayUp || !snap.Dns.Ok || !snap.Https.Ok {
		t.Fatalf("expected healthy initial snapshot, got %v", snap)
	}

	// Simulate WAN outage (gateway stays up, all external targets fail for 15s)
	extDown.Store(true)
	nowUnix.Add(2)
	p.runICMPRound()
	if activeOutageScope(p) != "" {
		t.Fatalf("should not mark outage before threshold")
	}
	nowUnix.Add(12)
	p.runICMPRound()
	if got := activeOutageScope(p); got != "wan" {
		t.Fatalf("expected active outage scope=wan, got %q", got)
	}

	// Recover after 30s total outage
	extDown.Store(false)
	nowUnix.Add(18)
	p.runICMPRound()

	after, _ := p.Snapshot()
	if !after.WanUp || after.Outages.ActiveOutageScope != "" {
		t.Fatalf("expected recovered WAN state, got %v", after)
	}
	if after.Outages.WanOutagesTotal != 1 || len(after.Outages.RecentOutages) != 1 {
		t.Fatalf("expected 1 persisted WAN outage, got %v", after.Outages)
	}
	if after.Outages.RecentOutages[0].DurationSeconds != 30 {
		t.Fatalf("expected 30s outage duration, got %.1f", after.Outages.RecentOutages[0].DurationSeconds)
	}

	// Verify state survives restart into a brand new Prober instance.
	restarted := newProberUnstarted(cfg)
	restarted.nowFn = p.nowFn
	restarted.pingFn = p.pingFn
	restarted.runICMPRound()
	reSnap, _ := restarted.Snapshot()
	if reSnap.Outages.WanOutagesTotal != 1 || len(reSnap.Outages.RecentOutages) != 1 {
		t.Fatalf("expected persisted outage state after restart, got %v", reSnap.Outages)
	}

	// Verify Prometheus collector gathers cleanly.
	reg := prometheus.NewRegistry()
	reg.MustRegister(NewMetricsCollector(p))
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather failed: %v", err)
	}
	found := make(map[string]bool, len(families))
	for _, mf := range families {
		found[mf.GetName()] = true
	}
	for _, want := range []string{
		"gohome_internet_wan_up",
		"gohome_internet_gateway_up",
		"gohome_internet_icmp_rtt_milliseconds",
		"gohome_internet_icmp_probes_sent_total",
		"gohome_internet_dns_lookup_milliseconds",
		"gohome_internet_https_ttfb_milliseconds",
		"gohome_internet_outages_total",
		"gohome_internet_last_outage_duration_seconds",
	} {
		if !found[want] {
			t.Errorf("missing expected metric %q", want)
		}
	}
}

func activeOutageScope(p *Prober) string {
	status, _ := p.Snapshot()
	return status.Outages.ActiveOutageScope
}

func TestDefaultHTTPSCheckMeasuresTTFBAndColo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ip=192.0.2.10\ncolo=AMS\n"))
	}))
	defer srv.Close()

	ttfb, total, code, colo, err := defaultHTTPSCheck(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("defaultHTTPSCheck failed: %v", err)
	}
	if code != http.StatusOK || colo != "AMS" {
		t.Fatalf("unexpected code=%d colo=%q", code, colo)
	}
	if ttfb <= 0 || total < ttfb {
		t.Fatalf("unexpected timings ttfb=%v total=%v", ttfb, total)
	}
}
