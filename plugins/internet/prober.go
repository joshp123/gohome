package internet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const maxPersistedOutages = 50

var icmpRTTBucketsMs = []float64{
	0.25, 0.5, 1, 2, 3, 5, 8, 12, 20, 35, 50, 100, 250, 500, 1000,
}

// OutageRecord holds one completed WAN or LAN outage interval.
type OutageRecord struct {
	Scope           string    `json:"scope"`
	StartedAt       time.Time `json:"started_at"`
	EndedAt         time.Time `json:"ended_at"`
	DurationSeconds float64   `json:"duration_seconds"`
}

// OutageState is the file that keeps completed outages across restarts.
type OutageState struct {
	WanOutagesTotal uint64         `json:"wan_outages_total"`
	LanOutagesTotal uint64         `json:"lan_outages_total"`
	RecentOutages   []OutageRecord `json:"recent_outages"`
}

type pingFunc func(addr string, seq uint16, timeout time.Duration) (time.Duration, error)
type dnsLookupFunc func(ctx context.Context, resolver, domain string) (time.Duration, error)
type httpsCheckFunc func(ctx context.Context, urlStr string) (ttfb, total time.Duration, statusCode int, colo string, err error)

// Prober runs concurrent background ICMP, DNS, and HTTPS health probes for as long as gohome runs.
type Prober struct {
	cfg RuntimeConfig

	pingFn  pingFunc
	dnsFn   dnsLookupFunc
	httpsFn httpsCheckFunc
	nowFn   func() time.Time

	icmpRTTHist  *prometheus.HistogramVec
	icmpSequence uint16 // only for runICMPRound

	mu                sync.Mutex
	status            *internetv1.InternetStatus // everything but the outages
	lastSuccess       time.Time                  // zero until the first ICMP round
	outages           OutageState
	failSince         time.Time
	activeOutageScope string
	activeOutageStart time.Time
}

// NewProber creates and starts background active network probing.
func NewProber(cfg RuntimeConfig) *Prober {
	p := newProberUnstarted(cfg)
	go every(icmpInterval, p.runICMPRound)
	go every(dnsInterval, p.runDNSRound)
	go every(httpsInterval, p.runHTTPSRound)
	return p
}

func every(interval time.Duration, round func()) {
	round()
	for range time.Tick(interval) {
		round()
	}
}

func newProberUnstarted(cfg RuntimeConfig) *Prober {
	p := &Prober{
		cfg:     cfg,
		pingFn:  pingIPv4,
		dnsFn:   defaultDNSLookup,
		httpsFn: defaultHTTPSCheck,
		nowFn:   time.Now,
		icmpRTTHist: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "gohome_internet_icmp_rtt_milliseconds",
			Help:    "ICMP echo round-trip latency distribution in milliseconds",
			Buckets: icmpRTTBucketsMs,
		}, []string{"target", "role"}),
		status: &internetv1.InternetStatus{
			Dns:   &internetv1.DnsProbeStatus{Resolver: cfg.DNSResolver},
			Https: &internetv1.HttpsProbeStatus{Target: httpsTargetName},
		},
	}
	for _, target := range cfg.Targets {
		p.status.IcmpTargets = append(p.status.IcmpTargets, &internetv1.IcmpTargetStatus{Name: target.Name, Role: target.Role})
	}
	p.loadOutageState()
	return p
}

func (p *Prober) runICMPRound() {
	type result struct {
		rtt time.Duration
		err error
	}
	results := make([]result, len(p.cfg.Targets))
	p.icmpSequence++
	sequence := p.icmpSequence
	var round sync.WaitGroup
	for i, target := range p.cfg.Targets {
		round.Add(1)
		go func() {
			defer round.Done()
			results[i].rtt, results[i].err = p.pingFn(target.Address, sequence, icmpTimeout)
		}()
	}
	round.Wait()

	p.mu.Lock()
	defer p.mu.Unlock()
	wanUp, gatewayUp := false, false
	var failures []error
	for i, target := range p.status.IcmpTargets {
		target.ProbesSent++
		target.Reachable = results[i].err == nil
		if !target.Reachable {
			target.ProbesFailed++
			failures = append(failures, results[i].err)
			continue
		}
		rttMs := milliseconds(results[i].rtt)
		if target.LastRttMilliseconds != nil {
			difference := math.Abs(rttMs - *target.LastRttMilliseconds)
			jitter := difference
			if target.JitterMilliseconds != nil {
				jitter = *target.JitterMilliseconds + (difference-*target.JitterMilliseconds)/8.0
			}
			target.JitterMilliseconds = &jitter
		}
		target.LastRttMilliseconds = &rttMs
		p.icmpRTTHist.WithLabelValues(target.Name, target.Role).Observe(rttMs)

		if target.Role == "gateway" {
			gatewayUp = true
		} else {
			wanUp = true
		}
	}

	p.lastSuccess = p.nowFn()
	p.status.WanUp = wanUp
	p.status.GatewayUp = gatewayUp
	p.trackOutage(p.lastSuccess, failures)
}

// trackOutage needs p.mu.
func (p *Prober) trackOutage(now time.Time, failures []error) {
	if !p.status.WanUp {
		if p.failSince.IsZero() {
			p.failSince = now
		}
		if p.activeOutageScope == "" && now.Sub(p.failSince) >= outageThreshold {
			p.activeOutageScope = "wan"
			if !p.status.GatewayUp {
				p.activeOutageScope = "lan"
			}
			p.activeOutageStart = p.failSince
			log.Printf("internet: %s outage since %s: %v", p.activeOutageScope, p.failSince.Format(time.RFC3339), failures)
		}
		return
	}
	p.failSince = time.Time{}
	if p.activeOutageScope == "" {
		return
	}

	if p.activeOutageScope == "lan" {
		p.outages.LanOutagesTotal++
	} else {
		p.outages.WanOutagesTotal++
	}
	p.outages.RecentOutages = append(p.outages.RecentOutages, OutageRecord{
		Scope:           p.activeOutageScope,
		StartedAt:       p.activeOutageStart.UTC(),
		EndedAt:         now.UTC(),
		DurationSeconds: now.Sub(p.activeOutageStart).Seconds(),
	})
	if extra := len(p.outages.RecentOutages) - maxPersistedOutages; extra > 0 {
		p.outages.RecentOutages = p.outages.RecentOutages[extra:]
	}
	p.activeOutageScope = ""
	p.activeOutageStart = time.Time{}
	if err := p.saveOutageState(); err != nil {
		log.Printf("internet: outage counts not saved, a restart will lose them: %v", err)
	}
}

func (p *Prober) runDNSRound() {
	p.mu.Lock()
	domain := dnsProbeDomains[p.status.Dns.ChecksTotal%uint64(len(dnsProbeDomains))]
	p.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), dnsTimeout)
	defer cancel()
	lookup, err := p.dnsFn(ctx, p.cfg.DNSResolver, domain)

	p.mu.Lock()
	defer p.mu.Unlock()
	dns := p.status.Dns
	logNewFailure("DNS", dns.Ok || dns.ChecksTotal == 0, err)
	dns.ChecksTotal++
	dns.ObservedAt = timestamppb.New(p.nowFn())
	dns.Ok = err == nil
	if err != nil {
		dns.FailuresTotal++
		return
	}
	dns.LookupMilliseconds = proto.Float64(milliseconds(lookup))
}

func (p *Prober) runHTTPSRound() {
	ctx, cancel := context.WithTimeout(context.Background(), httpsTimeout)
	defer cancel()
	ttfb, total, statusCode, colo, err := p.httpsFn(ctx, httpsURL)
	if err == nil && (statusCode < 200 || statusCode >= 300) {
		err = fmt.Errorf("%s returned HTTP %d", httpsURL, statusCode)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	https := p.status.Https
	logNewFailure("HTTPS", https.Ok || https.ChecksTotal == 0, err)
	https.ChecksTotal++
	https.ObservedAt = timestamppb.New(p.nowFn())
	https.StatusCode = uint32(statusCode)
	https.EdgeLocation = colo
	https.Ok = err == nil
	if err != nil {
		https.FailuresTotal++
		return
	}
	https.TtfbMilliseconds = proto.Float64(milliseconds(ttfb))
	https.TotalMilliseconds = proto.Float64(milliseconds(total))
}

// logNewFailure logs the first of a run of failures.
func logNewFailure(check string, wasOK bool, err error) {
	if err != nil && wasOK {
		log.Printf("internet: %s check failed: %v", check, err)
	}
}

func milliseconds(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000.0
}

// Snapshot returns a copy of the current state and the time of the last ICMP round, which is zero before the first.
func (p *Prober) Snapshot() (*internetv1.InternetStatus, time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	status := proto.Clone(p.status).(*internetv1.InternetStatus)
	status.ObservedAt = timestamppb.New(p.nowFn())
	status.Outages = &internetv1.OutageSummary{
		WanOutagesTotal:   p.outages.WanOutagesTotal,
		LanOutagesTotal:   p.outages.LanOutagesTotal,
		ActiveOutageScope: p.activeOutageScope,
	}
	if !p.activeOutageStart.IsZero() {
		status.Outages.ActiveOutageStartedAt = timestamppb.New(p.activeOutageStart)
	}
	for _, record := range p.outages.RecentOutages {
		status.Outages.RecentOutages = append(status.Outages.RecentOutages, &internetv1.OutageRecord{
			Scope:           record.Scope,
			StartedAt:       timestamppb.New(record.StartedAt),
			EndedAt:         timestamppb.New(record.EndedAt),
			DurationSeconds: record.DurationSeconds,
		})
	}
	return status, p.lastSuccess
}

func (p *Prober) loadOutageState() {
	raw, err := os.ReadFile(p.cfg.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(raw, &p.outages)
	}
	if err != nil {
		log.Printf("internet: outage counts start at 0, %s is unreadable: %v", p.cfg.StateFile, err)
		p.outages = OutageState{}
	}
}

// saveOutageState needs p.mu.
func (p *Prober) saveOutageState() error {
	data, err := json.MarshalIndent(p.outages, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.cfg.StateFile), 0o755); err != nil {
		return err
	}
	temporary := p.cfg.StateFile + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, p.cfg.StateFile)
}

func defaultDNSLookup(ctx context.Context, resolver, domain string) (time.Duration, error) {
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "udp", net.JoinHostPort(resolver, "53"))
		},
	}
	start := time.Now()
	_, err := r.LookupHost(ctx, domain)
	return time.Since(start), err
}

// defaultHTTPSCheck opens a new connection each time, so that the timings include one.
func defaultHTTPSCheck(ctx context.Context, urlStr string) (ttfb, total time.Duration, statusCode int, colo string, err error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	client := &http.Client{Transport: transport}

	start := time.Now()
	var firstByte time.Time
	trace := &httptrace.ClientTrace{
		GotFirstResponseByte: func() { firstByte = time.Now() },
	}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, urlStr, nil)
	if err != nil {
		return 0, 0, 0, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, time.Since(start), 0, "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	ttfb, total = firstByte.Sub(start), time.Since(start)
	if err != nil {
		return ttfb, total, resp.StatusCode, "", err
	}
	for line := range strings.Lines(string(body)) {
		if location, ok := strings.CutPrefix(line, "colo="); ok {
			colo = strings.TrimSpace(location)
			break
		}
	}
	return ttfb, total, resp.StatusCode, colo, nil
}
