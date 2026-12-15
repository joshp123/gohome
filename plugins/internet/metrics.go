package internet

import (
	"github.com/prometheus/client_golang/prometheus"
)

// MetricsCollector exports instant non-blocking snapshots from the background internet Prober.
type MetricsCollector struct {
	prober *Prober

	scrapeOKDesc         *prometheus.Desc
	lastSuccessDesc      *prometheus.Desc
	wanUpDesc            *prometheus.Desc
	gatewayUpDesc        *prometheus.Desc
	icmpRTTLastDesc      *prometheus.Desc
	icmpJitterDesc       *prometheus.Desc
	icmpSentDesc         *prometheus.Desc
	icmpFailedDesc       *prometheus.Desc
	dnsOKDesc            *prometheus.Desc
	dnsLookupDesc        *prometheus.Desc
	dnsChecksDesc        *prometheus.Desc
	dnsFailuresDesc      *prometheus.Desc
	httpsOKDesc          *prometheus.Desc
	httpsTTFBDesc        *prometheus.Desc
	httpsTotalDesc       *prometheus.Desc
	httpsChecksDesc      *prometheus.Desc
	httpsFailuresDesc    *prometheus.Desc
	outagesTotalDesc     *prometheus.Desc
	lastOutageDurDesc    *prometheus.Desc
	lastOutageTSDesc     *prometheus.Desc
}

// NewMetricsCollector builds a Prometheus collector backed by prober.
func NewMetricsCollector(prober *Prober) *MetricsCollector {
	targetLabels := []string{"target", "role"}
	return &MetricsCollector{
		prober: prober,
		scrapeOKDesc: prometheus.NewDesc(
			"gohome_internet_scrape_success",
			"Whether the internet prober has completed at least one probe cycle (1=ok, 0=not ready)",
			nil, nil,
		),
		lastSuccessDesc: prometheus.NewDesc(
			"gohome_internet_last_success_timestamp_seconds",
			"Timestamp of the most recent completed internet probe round (epoch seconds)",
			nil, nil,
		),
		wanUpDesc: prometheus.NewDesc(
			"gohome_internet_wan_up",
			"Upstream internet reachability across external ICMP targets (1=up, 0=all unreachable)",
			nil, nil,
		),
		gatewayUpDesc: prometheus.NewDesc(
			"gohome_internet_gateway_up",
			"Local LAN gateway ICMP reachability (1=up, 0=unreachable)",
			nil, nil,
		),
		icmpRTTLastDesc: prometheus.NewDesc(
			"gohome_internet_icmp_rtt_last_milliseconds",
			"Most recent successful ICMP echo round-trip latency in milliseconds",
			targetLabels, nil,
		),
		icmpJitterDesc: prometheus.NewDesc(
			"gohome_internet_icmp_jitter_milliseconds",
			"Smoothed inter-probe ICMP latency jitter in milliseconds",
			targetLabels, nil,
		),
		icmpSentDesc: prometheus.NewDesc(
			"gohome_internet_icmp_probes_sent_total",
			"Total ICMP echo probes sent to target",
			targetLabels, nil,
		),
		icmpFailedDesc: prometheus.NewDesc(
			"gohome_internet_icmp_probes_failed_total",
			"Total ICMP echo probes that timed out or failed for target",
			targetLabels, nil,
		),
		dnsOKDesc: prometheus.NewDesc(
			"gohome_internet_dns_ok",
			"Last synthetic DNS resolution check result (1=ok, 0=error)",
			[]string{"resolver"}, nil,
		),
		dnsLookupDesc: prometheus.NewDesc(
			"gohome_internet_dns_lookup_milliseconds",
			"Last successful synthetic DNS lookup duration in milliseconds",
			[]string{"resolver"}, nil,
		),
		dnsChecksDesc: prometheus.NewDesc(
			"gohome_internet_dns_checks_total",
			"Total synthetic DNS checks executed",
			[]string{"resolver"}, nil,
		),
		dnsFailuresDesc: prometheus.NewDesc(
			"gohome_internet_dns_failures_total",
			"Total synthetic DNS checks that failed",
			[]string{"resolver"}, nil,
		),
		httpsOKDesc: prometheus.NewDesc(
			"gohome_internet_https_ok",
			"Last lightweight HTTPS probe reachability (1=ok, 0=error)",
			[]string{"target"}, nil,
		),
		httpsTTFBDesc: prometheus.NewDesc(
			"gohome_internet_https_ttfb_milliseconds",
			"Time to first response byte for the lightweight HTTPS probe in milliseconds",
			[]string{"target"}, nil,
		),
		httpsTotalDesc: prometheus.NewDesc(
			"gohome_internet_https_total_milliseconds",
			"Total request duration for the lightweight HTTPS probe in milliseconds",
			[]string{"target"}, nil,
		),
		httpsChecksDesc: prometheus.NewDesc(
			"gohome_internet_https_checks_total",
			"Total lightweight HTTPS probes executed",
			[]string{"target"}, nil,
		),
		httpsFailuresDesc: prometheus.NewDesc(
			"gohome_internet_https_failures_total",
			"Total lightweight HTTPS probes that failed",
			[]string{"target"}, nil,
		),
		outagesTotalDesc: prometheus.NewDesc(
			"gohome_internet_outages_total",
			"Confirmed outages persisted across restarts by scope (wan or lan)",
			[]string{"scope"}, nil,
		),
		lastOutageDurDesc: prometheus.NewDesc(
			"gohome_internet_last_outage_duration_seconds",
			"Duration in seconds of the most recent completed outage by scope",
			[]string{"scope"}, nil,
		),
		lastOutageTSDesc: prometheus.NewDesc(
			"gohome_internet_last_outage_timestamp_seconds",
			"Restoration timestamp of the most recent completed outage by scope (epoch seconds)",
			[]string{"scope"}, nil,
		),
	}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	c.prober.icmpRTTHist.Describe(ch)
	descs := []*prometheus.Desc{
		c.scrapeOKDesc, c.lastSuccessDesc, c.wanUpDesc, c.gatewayUpDesc,
		c.icmpRTTLastDesc, c.icmpJitterDesc, c.icmpSentDesc, c.icmpFailedDesc,
		c.dnsOKDesc, c.dnsLookupDesc, c.dnsChecksDesc, c.dnsFailuresDesc,
		c.httpsOKDesc, c.httpsTTFBDesc, c.httpsTotalDesc, c.httpsChecksDesc, c.httpsFailuresDesc,
		c.outagesTotalDesc, c.lastOutageDurDesc, c.lastOutageTSDesc,
	}
	for _, d := range descs {
		ch <- d
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	c.prober.icmpRTTHist.Collect(ch)
	snap := c.prober.Snapshot()

	if !snap.Ready {
		ch <- prometheus.MustNewConstMetric(c.scrapeOKDesc, prometheus.GaugeValue, 0)
		return
	}

	ch <- prometheus.MustNewConstMetric(c.scrapeOKDesc, prometheus.GaugeValue, 1)
	if !snap.LastSuccessTimestamp.IsZero() {
		ch <- prometheus.MustNewConstMetric(c.lastSuccessDesc, prometheus.GaugeValue, float64(snap.LastSuccessTimestamp.Unix()))
	}
	ch <- prometheus.MustNewConstMetric(c.wanUpDesc, prometheus.GaugeValue, boolFloat(snap.WanUp))
	ch <- prometheus.MustNewConstMetric(c.gatewayUpDesc, prometheus.GaugeValue, boolFloat(snap.GatewayUp))

	for _, t := range snap.Targets {
		ch <- prometheus.MustNewConstMetric(c.icmpSentDesc, prometheus.CounterValue, float64(t.ProbesSent), t.Name, t.Role)
		ch <- prometheus.MustNewConstMetric(c.icmpFailedDesc, prometheus.CounterValue, float64(t.ProbesFailed), t.Name, t.Role)
		if t.Reachable && t.LastRTTMs != nil {
			ch <- prometheus.MustNewConstMetric(c.icmpRTTLastDesc, prometheus.GaugeValue, *t.LastRTTMs, t.Name, t.Role)
		}
		if t.JitterMs != nil {
			ch <- prometheus.MustNewConstMetric(c.icmpJitterDesc, prometheus.GaugeValue, *t.JitterMs, t.Name, t.Role)
		}
	}

	if snap.DNS != nil && snap.DNS.ChecksTotal > 0 {
		ch <- prometheus.MustNewConstMetric(c.dnsOKDesc, prometheus.GaugeValue, boolFloat(snap.DNS.OK), snap.DNS.Resolver)
		ch <- prometheus.MustNewConstMetric(c.dnsChecksDesc, prometheus.CounterValue, float64(snap.DNS.ChecksTotal), snap.DNS.Resolver)
		ch <- prometheus.MustNewConstMetric(c.dnsFailuresDesc, prometheus.CounterValue, float64(snap.DNS.FailuresTotal), snap.DNS.Resolver)
		if snap.DNS.OK && snap.DNS.LookupMs != nil {
			ch <- prometheus.MustNewConstMetric(c.dnsLookupDesc, prometheus.GaugeValue, *snap.DNS.LookupMs, snap.DNS.Resolver)
		}
	}

	if snap.HTTPS != nil && snap.HTTPS.ChecksTotal > 0 {
		ch <- prometheus.MustNewConstMetric(c.httpsOKDesc, prometheus.GaugeValue, boolFloat(snap.HTTPS.OK), snap.HTTPS.Target)
		ch <- prometheus.MustNewConstMetric(c.httpsChecksDesc, prometheus.CounterValue, float64(snap.HTTPS.ChecksTotal), snap.HTTPS.Target)
		ch <- prometheus.MustNewConstMetric(c.httpsFailuresDesc, prometheus.CounterValue, float64(snap.HTTPS.FailuresTotal), snap.HTTPS.Target)
		if snap.HTTPS.OK && snap.HTTPS.TTFBMs != nil {
			ch <- prometheus.MustNewConstMetric(c.httpsTTFBDesc, prometheus.GaugeValue, *snap.HTTPS.TTFBMs, snap.HTTPS.Target)
		}
		if snap.HTTPS.OK && snap.HTTPS.TotalMs != nil {
			ch <- prometheus.MustNewConstMetric(c.httpsTotalDesc, prometheus.GaugeValue, *snap.HTTPS.TotalMs, snap.HTTPS.Target)
		}
	}

	ch <- prometheus.MustNewConstMetric(c.outagesTotalDesc, prometheus.CounterValue, float64(snap.Outages.WanOutagesTotal), "wan")
	ch <- prometheus.MustNewConstMetric(c.outagesTotalDesc, prometheus.CounterValue, float64(snap.Outages.LanOutagesTotal), "lan")

	latestByScope := make(map[string]OutageRecord)
	for _, rec := range snap.Outages.RecentOutages {
		prev, ok := latestByScope[rec.Scope]
		if !ok || rec.EndedAt.After(prev.EndedAt) {
			latestByScope[rec.Scope] = rec
		}
	}
	for scope, rec := range latestByScope {
		ch <- prometheus.MustNewConstMetric(c.lastOutageDurDesc, prometheus.GaugeValue, rec.DurationSeconds, scope)
		ch <- prometheus.MustNewConstMetric(c.lastOutageTSDesc, prometheus.GaugeValue, float64(rec.EndedAt.Unix()), scope)
	}
}

func boolFloat(v bool) float64 {
	if v {
		return 1.0
	}
	return 0.0
}
