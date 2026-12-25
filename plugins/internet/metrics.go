package internet

import (
	"github.com/joshp123/gohome/internal/core"
	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
	"github.com/prometheus/client_golang/prometheus"
)

func internetDesc(name, help string, labels ...string) *prometheus.Desc {
	return prometheus.NewDesc("gohome_internet_"+name, help, labels, nil)
}

var (
	scrapeSuccessDesc      = internetDesc("scrape_success", "Whether the internet prober has completed at least one probe cycle (1=ok, 0=not ready)")
	lastSuccessDesc        = internetDesc("last_success_timestamp_seconds", "Timestamp of the most recent completed internet probe round (epoch seconds)")
	wanUpDesc              = internetDesc("wan_up", "Upstream internet reachability across external ICMP targets (1=up, 0=all unreachable)")
	gatewayUpDesc          = internetDesc("gateway_up", "Local LAN gateway ICMP reachability (1=up, 0=unreachable)")
	icmpRTTLastDesc        = internetDesc("icmp_rtt_last_milliseconds", "Most recent successful ICMP echo round-trip latency in milliseconds", "target", "role")
	icmpJitterDesc         = internetDesc("icmp_jitter_milliseconds", "Smoothed inter-probe ICMP latency jitter in milliseconds", "target", "role")
	icmpSentDesc           = internetDesc("icmp_probes_sent_total", "Total ICMP echo probes sent to target", "target", "role")
	icmpFailedDesc         = internetDesc("icmp_probes_failed_total", "Total ICMP echo probes that timed out or failed for target", "target", "role")
	dnsOKDesc              = internetDesc("dns_ok", "Last synthetic DNS resolution check result (1=ok, 0=error)", "resolver")
	dnsLookupDesc          = internetDesc("dns_lookup_milliseconds", "Last successful synthetic DNS lookup duration in milliseconds", "resolver")
	dnsChecksDesc          = internetDesc("dns_checks_total", "Total synthetic DNS checks executed", "resolver")
	dnsFailuresDesc        = internetDesc("dns_failures_total", "Total synthetic DNS checks that failed", "resolver")
	httpsOKDesc            = internetDesc("https_ok", "Last lightweight HTTPS probe reachability (1=ok, 0=error)", "target")
	httpsTTFBDesc          = internetDesc("https_ttfb_milliseconds", "Time to first response byte for the lightweight HTTPS probe in milliseconds", "target")
	httpsTotalDesc         = internetDesc("https_total_milliseconds", "Total request duration for the lightweight HTTPS probe in milliseconds", "target")
	httpsChecksDesc        = internetDesc("https_checks_total", "Total lightweight HTTPS probes executed", "target")
	httpsFailuresDesc      = internetDesc("https_failures_total", "Total lightweight HTTPS probes that failed", "target")
	outagesTotalDesc       = internetDesc("outages_total", "Confirmed outages persisted across restarts by scope (wan or lan)", "scope")
	lastOutageDurationDesc = internetDesc("last_outage_duration_seconds", "Duration in seconds of the most recent completed outage by scope", "scope")
	lastOutageTimeDesc     = internetDesc("last_outage_timestamp_seconds", "Restoration timestamp of the most recent completed outage by scope (epoch seconds)", "scope")
)

// MetricsCollector exports the Prober's current state. A scrape sends no probes.
type MetricsCollector struct {
	prober *Prober
}

func NewMetricsCollector(prober *Prober) *MetricsCollector {
	return &MetricsCollector{prober: prober}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	c.prober.icmpRTTHist.Describe(ch)
	for _, desc := range []*prometheus.Desc{scrapeSuccessDesc, lastSuccessDesc, wanUpDesc, gatewayUpDesc, icmpRTTLastDesc, icmpJitterDesc, icmpSentDesc, icmpFailedDesc, dnsOKDesc, dnsLookupDesc, dnsChecksDesc, dnsFailuresDesc, httpsOKDesc, httpsTTFBDesc, httpsTotalDesc, httpsChecksDesc, httpsFailuresDesc, outagesTotalDesc, lastOutageDurationDesc, lastOutageTimeDesc} {
		ch <- desc
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	c.prober.icmpRTTHist.Collect(ch)
	status, lastRound := c.prober.Snapshot()
	if lastRound.IsZero() {
		ch <- prometheus.MustNewConstMetric(scrapeSuccessDesc, prometheus.GaugeValue, 0)
		return
	}

	ch <- prometheus.MustNewConstMetric(scrapeSuccessDesc, prometheus.GaugeValue, 1)
	ch <- prometheus.MustNewConstMetric(lastSuccessDesc, prometheus.GaugeValue, float64(lastRound.Unix()))
	ch <- prometheus.MustNewConstMetric(wanUpDesc, prometheus.GaugeValue, core.BoolMetricValue(status.WanUp))
	ch <- prometheus.MustNewConstMetric(gatewayUpDesc, prometheus.GaugeValue, core.BoolMetricValue(status.GatewayUp))

	for _, t := range status.IcmpTargets {
		ch <- prometheus.MustNewConstMetric(icmpSentDesc, prometheus.CounterValue, float64(t.ProbesSent), t.Name, t.Role)
		ch <- prometheus.MustNewConstMetric(icmpFailedDesc, prometheus.CounterValue, float64(t.ProbesFailed), t.Name, t.Role)
		if t.Reachable {
			core.EmitMetricIfPresent(ch, icmpRTTLastDesc, prometheus.GaugeValue, t.LastRttMilliseconds, t.Name, t.Role)
		}
		core.EmitMetricIfPresent(ch, icmpJitterDesc, prometheus.GaugeValue, t.JitterMilliseconds, t.Name, t.Role)
	}

	if dns := status.Dns; dns.ChecksTotal > 0 {
		ch <- prometheus.MustNewConstMetric(dnsOKDesc, prometheus.GaugeValue, core.BoolMetricValue(dns.Ok), dns.Resolver)
		ch <- prometheus.MustNewConstMetric(dnsChecksDesc, prometheus.CounterValue, float64(dns.ChecksTotal), dns.Resolver)
		ch <- prometheus.MustNewConstMetric(dnsFailuresDesc, prometheus.CounterValue, float64(dns.FailuresTotal), dns.Resolver)
		if dns.Ok {
			core.EmitMetricIfPresent(ch, dnsLookupDesc, prometheus.GaugeValue, dns.LookupMilliseconds, dns.Resolver)
		}
	}

	if https := status.Https; https.ChecksTotal > 0 {
		ch <- prometheus.MustNewConstMetric(httpsOKDesc, prometheus.GaugeValue, core.BoolMetricValue(https.Ok), https.Target)
		ch <- prometheus.MustNewConstMetric(httpsChecksDesc, prometheus.CounterValue, float64(https.ChecksTotal), https.Target)
		ch <- prometheus.MustNewConstMetric(httpsFailuresDesc, prometheus.CounterValue, float64(https.FailuresTotal), https.Target)
		if https.Ok {
			core.EmitMetricIfPresent(ch, httpsTTFBDesc, prometheus.GaugeValue, https.TtfbMilliseconds, https.Target)
			core.EmitMetricIfPresent(ch, httpsTotalDesc, prometheus.GaugeValue, https.TotalMilliseconds, https.Target)
		}
	}

	ch <- prometheus.MustNewConstMetric(outagesTotalDesc, prometheus.CounterValue, float64(status.Outages.WanOutagesTotal), "wan")
	ch <- prometheus.MustNewConstMetric(outagesTotalDesc, prometheus.CounterValue, float64(status.Outages.LanOutagesTotal), "lan")

	latestByScope := make(map[string]*internetv1.OutageRecord) // the list is oldest first
	for _, outage := range status.Outages.RecentOutages {
		latestByScope[outage.Scope] = outage
	}
	for scope, outage := range latestByScope {
		ch <- prometheus.MustNewConstMetric(lastOutageDurationDesc, prometheus.GaugeValue, outage.DurationSeconds, scope)
		ch <- prometheus.MustNewConstMetric(lastOutageTimeDesc, prometheus.GaugeValue, float64(outage.EndedAt.Seconds), scope)
	}
}
