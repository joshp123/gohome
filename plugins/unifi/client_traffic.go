package unifi

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	unifiv1 "github.com/joshp123/gohome/proto/gen/plugins/unifi/v1"
	"github.com/prometheus/client_golang/prometheus"
)

const trafficWindow = 5 * time.Minute

type clientBytes struct {
	down, up uint64
}

type clientTrafficCounters struct {
	// UniFi revises the open interval and can still post bytes just after it closes.
	// Keep the high-water marks separate so a revision cannot look like a reset.
	windows map[time.Time]map[string]clientBytes
	totals  map[string]clientBytes
}

// collectClientWAN needs c.mu.
func (c *MetricsCollector) collectClientWAN(ctx context.Context, summary *unifiv1.SiteSummary, connected []NetworkClientTelemetry, ch chan<- prometheus.Metric) error {
	now := summary.ObservedAt.AsTime()
	start := now.Truncate(trafficWindow)
	previous := start.Add(-trafficWindow)
	clients := make(map[string]NetworkClientTelemetry, len(connected))
	for _, cli := range connected {
		clients[cli.MAC] = cli
	}

	counters := &c.traffic
	if counters.windows == nil {
		counters.windows = make(map[time.Time]map[string]clientBytes)
	}
	for t := range counters.windows {
		if t.Before(previous) {
			delete(counters.windows, t)
		}
	}
	if counters.windows[previous] != nil {
		closed, err := c.client.readClientTraffic(ctx, previous, start, clients)
		if err != nil {
			return err
		}
		counters.observe(previous, closed)
		if now.Sub(start) >= time.Minute {
			delete(counters.windows, previous)
		}
	}
	current, err := c.client.readClientTraffic(ctx, start, start.Add(trafficWindow), clients)
	if err != nil {
		return err
	}
	counters.observe(start, current)

	for mac := range counters.totals {
		if _, ok := clients[mac]; !ok {
			delete(counters.totals, mac)
		}
	}
	for mac, cli := range clients {
		total := counters.totals[mac]
		ch <- prometheus.MustNewConstMetric(clientWanDownDesc, prometheus.CounterValue, float64(total.down), summary.Site, mac, cli.Name, cli.connection())
		ch <- prometheus.MustNewConstMetric(clientWanUpDesc, prometheus.CounterValue, float64(total.up), summary.Site, mac, cli.Name, cli.connection())
	}
	return nil
}

func (c *clientTrafficCounters) observe(start time.Time, readings map[string]clientBytes) {
	first := c.totals == nil
	if first {
		c.totals = make(map[string]clientBytes)
	}
	if c.windows[start] == nil {
		c.windows[start] = make(map[string]clientBytes)
	}
	for mac, value := range readings {
		old := c.windows[start][mac]
		high := clientBytes{max(value.down, old.down), max(value.up, old.up)}
		c.windows[start][mac] = high
		if !first {
			total := c.totals[mac]
			total.down += high.down - old.down
			total.up += high.up - old.up
			c.totals[mac] = total
		}
	}
}

func (c *Client) readClientTraffic(ctx context.Context, start, end time.Time, clients map[string]NetworkClientTelemetry) (map[string]clientBytes, error) {
	path := fmt.Sprintf("/proxy/network/v2/api/site/%s/traffic?start=%d&end=%d&includeUnidentified=true", url.PathEscape(c.site), start.UnixMilli(), end.UnixMilli())
	var resp trafficResponseWire
	if err := c.getJSON(ctx, path, &resp); err != nil {
		return nil, err
	}
	readings := make(map[string]clientBytes)
	for _, item := range resp.ClientUsageByApp {
		mac := strings.ToLower(strings.TrimSpace(item.Client.MAC))
		if mac == "" {
			continue
		}
		if _, ok := clients[mac]; !ok {
			name := resolveClientName(clientWireEntry{Name: item.Client.Name, Hostname: item.Client.Hostname, OUI: item.Client.OUI}, mac)
			clients[mac] = NetworkClientTelemetry{MAC: mac, Name: name, IsWired: item.Client.IsWired}
		}
		value := readings[mac]
		for _, usage := range item.UsageByApp {
			value.down += usage.BytesReceived
			value.up += usage.BytesTransmitted
		}
		readings[mac] = value
	}
	return readings, nil
}
