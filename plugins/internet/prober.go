package internet

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	maxPersistedOutages = 50
	dnsProbeTimeout     = 4 * time.Second
	httpsProbeTimeout   = 5 * time.Second
)

var icmpRTTBucketsMs = []float64{
	0.25, 0.5, 1, 2, 3, 5, 8, 12, 20, 35, 50, 100, 250, 500, 1000,
}

// TargetSnapshot holds live ICMP probe state for one target.
type TargetSnapshot struct {
	Name         string
	Role         string
	Reachable    bool
	LastRTTMs    *float64
	JitterMs     *float64
	ProbesSent   uint64
	ProbesFailed uint64
}

// DNSSnapshot holds live state for the synthetic DNS resolver probe.
type DNSSnapshot struct {
	Resolver      string
	OK            bool
	LookupMs      *float64
	ChecksTotal   uint64
	FailuresTotal uint64
	ObservedAt    time.Time
}

// HTTPSSnapshot holds live state for the lightweight HTTPS reachability probe.
type HTTPSSnapshot struct {
	Target        string
	OK            bool
	TTFBMs        *float64
	TotalMs       *float64
	StatusCode    uint32
	EdgeLocation  string
	ChecksTotal   uint64
	FailuresTotal uint64
	ObservedAt    time.Time
}

// OutageRecord holds one completed WAN or LAN outage interval.
type OutageRecord struct {
	Scope           string    `json:"scope"`
	StartedAt       time.Time `json:"started_at"`
	EndedAt         time.Time `json:"ended_at"`
	DurationSeconds float64   `json:"duration_seconds"`
}

// OutageState is persisted to disk so outages survive restarts and remote scrape gaps.
type OutageState struct {
	WanOutagesTotal uint64         `json:"wan_outages_total"`
	LanOutagesTotal uint64         `json:"lan_outages_total"`
	RecentOutages   []OutageRecord `json:"recent_outages"`
}

// StatusSnapshot is an immutable snapshot of all active probes and outage tracking.
type StatusSnapshot struct {
	Ready                bool
	WanUp                bool
	GatewayUp            bool
	Targets              []TargetSnapshot
	DNS                  *DNSSnapshot
	HTTPS                *HTTPSSnapshot
	Outages              OutageState
	ActiveOutageScope    string
	ActiveOutageStart    time.Time
	LastSuccessTimestamp time.Time
	ObservedAt           time.Time
}

type pingFunc func(ctx context.Context, addr string, seq uint16, timeout time.Duration) (time.Duration, error)
type dnsLookupFunc func(ctx context.Context, resolver, domain string) (time.Duration, error)
type httpsCheckFunc func(ctx context.Context, urlStr string) (ttfb, total time.Duration, statusCode int, colo string, err error)

// Prober runs concurrent background ICMP, DNS, and HTTPS health probes.
type Prober struct {
	cfg RuntimeConfig

	pingFn  pingFunc
	dnsFn   dnsLookupFunc
	httpsFn httpsCheckFunc
	nowFn   func() time.Time

	icmpRTTHist *prometheus.HistogramVec

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	seq    atomic.Uint32

	mu                 sync.RWMutex
	ready              bool
	wanUp              bool
	gatewayUp          bool
	hasGateway         bool
	targets            map[string]*TargetSnapshot
	dns                *DNSSnapshot
	https              *HTTPSSnapshot
	outages            OutageState
	failSince          time.Time
	activeOutageScope  string
	activeOutageStart  time.Time
	lastSuccess        time.Time
	dnsDomainIndex     int
}

// NewProber creates and starts background active network probing.
func NewProber(cfg RuntimeConfig) *Prober {
	p := newProberUnstarted(cfg)
	p.start()
	return p
}

func newProberUnstarted(cfg RuntimeConfig) *Prober {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Prober{
		cfg:     cfg,
		pingFn:  pingIPv4,
		dnsFn:   defaultDNSLookup,
		httpsFn: defaultHTTPSCheck,
		nowFn:   func() time.Time { return time.Now().UTC() },
		icmpRTTHist: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "gohome_internet_icmp_rtt_milliseconds",
			Help:    "ICMP echo round-trip latency distribution in milliseconds",
			Buckets: icmpRTTBucketsMs,
		}, []string{"target", "role"}),
		ctx:     ctx,
		cancel:  cancel,
		targets: make(map[string]*TargetSnapshot, len(cfg.Targets)),
	}
	for _, t := range cfg.Targets {
		if t.Role == "gateway" {
			p.hasGateway = true
		}
		p.targets[t.Name] = &TargetSnapshot{
			Name: t.Name,
			Role: t.Role,
		}
	}
	if cfg.DNSResolver != "" {
		p.dns = &DNSSnapshot{Resolver: cfg.DNSResolver}
	}
	p.https = &HTTPSSnapshot{Target: cfg.HTTPSTargetName}
	p.loadOutageState()
	return p
}

func (p *Prober) start() {
	p.wg.Add(1)
	go p.runICMPLoop()

	if p.cfg.DNSResolver != "" {
		p.wg.Add(1)
		go p.runDNSLoop()
	}

	p.wg.Add(1)
	go p.runHTTPSLoop()
}

// Close stops background probe goroutines and waits for them to exit.
func (p *Prober) Close() {
	p.cancel()
	p.wg.Wait()
}

func (p *Prober) runICMPLoop() {
	defer p.wg.Done()
	p.runICMPRound()
	ticker := time.NewTicker(p.cfg.ICMPInterval)
	defer ticker.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.C:
			p.runICMPRound()
		}
	}
}

func (p *Prober) runICMPRound() {
	seq := uint16(p.seq.Add(1))
	type result struct {
		target ProbeTarget
		rtt    time.Duration
		err    error
	}
	results := make([]result, len(p.cfg.Targets))
	var roundWG sync.WaitGroup
	for i, target := range p.cfg.Targets {
		roundWG.Add(1)
		go func(idx int, t ProbeTarget) {
			defer roundWG.Done()
			probeCtx, cancel := context.WithTimeout(p.ctx, p.cfg.ICMPTimeout)
			defer cancel()
			rtt, err := p.pingFn(probeCtx, t.Address, seq, p.cfg.ICMPTimeout)
			results[idx] = result{target: t, rtt: rtt, err: err}
		}(i, target)
	}
	roundWG.Wait()

	now := p.nowFn()
	p.mu.Lock()
	defer p.mu.Unlock()

	anyExternalUp := false
	gatewayUp := !p.hasGateway

	for _, res := range results {
		st := p.targets[res.target.Name]
		st.ProbesSent++
		if res.err != nil {
			st.ProbesFailed++
			st.Reachable = false
			continue
		}
		st.Reachable = true
		rttMs := float64(res.rtt.Microseconds()) / 1000.0
		if st.LastRTTMs != nil {
			diff := math.Abs(rttMs - *st.LastRTTMs)
			if st.JitterMs == nil {
				j := diff
				st.JitterMs = &j
			} else {
				j := *st.JitterMs + (diff-*st.JitterMs)/8.0
				st.JitterMs = &j
			}
		}
		val := rttMs
		st.LastRTTMs = &val
		p.icmpRTTHist.WithLabelValues(res.target.Name, res.target.Role).Observe(rttMs)

		if res.target.Role == "gateway" {
			gatewayUp = true
		} else {
			anyExternalUp = true
		}
	}

	p.ready = true
	p.wanUp = anyExternalUp
	p.gatewayUp = gatewayUp
	p.lastSuccess = now
	p.updateOutageStateLocked(now, anyExternalUp, gatewayUp)
}

func (p *Prober) updateOutageStateLocked(now time.Time, wanUp, gatewayUp bool) {
	if !wanUp {
		if p.failSince.IsZero() {
			p.failSince = now
		}
		if p.activeOutageScope == "" && now.Sub(p.failSince) >= p.cfg.OutageThreshold {
			scope := "wan"
			if p.hasGateway && !gatewayUp {
				scope = "lan"
			}
			p.activeOutageScope = scope
			p.activeOutageStart = p.failSince
		}
		return
	}

	// Connectivity is up; close any active confirmed outage.
	if p.activeOutageScope != "" {
		rec := OutageRecord{
			Scope:           p.activeOutageScope,
			StartedAt:       p.activeOutageStart,
			EndedAt:         now,
			DurationSeconds: now.Sub(p.activeOutageStart).Seconds(),
		}
		if p.activeOutageScope == "lan" {
			p.outages.LanOutagesTotal++
		} else {
			p.outages.WanOutagesTotal++
		}
		p.outages.RecentOutages = append(p.outages.RecentOutages, rec)
		if len(p.outages.RecentOutages) > maxPersistedOutages {
			p.outages.RecentOutages = p.outages.RecentOutages[len(p.outages.RecentOutages)-maxPersistedOutages:]
		}
		p.activeOutageScope = ""
		p.activeOutageStart = time.Time{}
		p.saveOutageStateLocked()
	}
	p.failSince = time.Time{}
}

func (p *Prober) runDNSLoop() {
	defer p.wg.Done()
	p.runDNSRound()
	ticker := time.NewTicker(p.cfg.DNSInterval)
	defer ticker.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.C:
			p.runDNSRound()
		}
	}
}

func (p *Prober) runDNSRound() {
	p.mu.Lock()
	domain := p.cfg.DNSProbeDomains[p.dnsDomainIndex%len(p.cfg.DNSProbeDomains)]
	p.dnsDomainIndex++
	p.mu.Unlock()

	probeCtx, cancel := context.WithTimeout(p.ctx, dnsProbeTimeout)
	defer cancel()
	dur, err := p.dnsFn(probeCtx, p.cfg.DNSResolver, domain)

	now := p.nowFn()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dns == nil {
		p.dns = &DNSSnapshot{Resolver: p.cfg.DNSResolver}
	}
	p.dns.ChecksTotal++
	p.dns.ObservedAt = now
	if err != nil {
		p.dns.OK = false
		p.dns.FailuresTotal++
		return
	}
	ms := float64(dur.Microseconds()) / 1000.0
	p.dns.OK = true
	p.dns.LookupMs = &ms
}

func (p *Prober) runHTTPSLoop() {
	defer p.wg.Done()
	p.runHTTPSRound()
	ticker := time.NewTicker(p.cfg.HTTPSInterval)
	defer ticker.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.C:
			p.runHTTPSRound()
		}
	}
}

func (p *Prober) runHTTPSRound() {
	probeCtx, cancel := context.WithTimeout(p.ctx, httpsProbeTimeout)
	defer cancel()
	ttfb, total, statusCode, colo, err := p.httpsFn(probeCtx, p.cfg.HTTPSURL)

	now := p.nowFn()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.https.ChecksTotal++
	p.https.ObservedAt = now
	p.https.StatusCode = uint32(statusCode)
	p.https.EdgeLocation = colo
	if err != nil || statusCode < 200 || statusCode >= 300 {
		p.https.OK = false
		p.https.FailuresTotal++
		return
	}
	ttfbMs := float64(ttfb.Microseconds()) / 1000.0
	totalMs := float64(total.Microseconds()) / 1000.0
	p.https.OK = true
	p.https.TTFBMs = &ttfbMs
	p.https.TotalMs = &totalMs
}

// Snapshot returns a thread-safe copy of all probe states.
func (p *Prober) Snapshot() StatusSnapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()

	snap := StatusSnapshot{
		Ready:                p.ready,
		WanUp:                p.wanUp,
		GatewayUp:            p.gatewayUp,
		Targets:              make([]TargetSnapshot, 0, len(p.cfg.Targets)),
		Outages:              OutageState{WanOutagesTotal: p.outages.WanOutagesTotal, LanOutagesTotal: p.outages.LanOutagesTotal},
		ActiveOutageScope:    p.activeOutageScope,
		ActiveOutageStart:    p.activeOutageStart,
		LastSuccessTimestamp: p.lastSuccess,
		ObservedAt:           p.nowFn(),
	}
	for _, t := range p.cfg.Targets {
		if st, ok := p.targets[t.Name]; ok {
			cp := *st
			if st.LastRTTMs != nil {
				v := *st.LastRTTMs
				cp.LastRTTMs = &v
			}
			if st.JitterMs != nil {
				v := *st.JitterMs
				cp.JitterMs = &v
			}
			snap.Targets = append(snap.Targets, cp)
		}
	}
	if p.dns != nil {
		cp := *p.dns
		if p.dns.LookupMs != nil {
			v := *p.dns.LookupMs
			cp.LookupMs = &v
		}
		snap.DNS = &cp
	}
	if p.https != nil {
		cp := *p.https
		if p.https.TTFBMs != nil {
			v := *p.https.TTFBMs
			cp.TTFBMs = &v
		}
		if p.https.TotalMs != nil {
			v := *p.https.TotalMs
			cp.TotalMs = &v
		}
		snap.HTTPS = &cp
	}
	if len(p.outages.RecentOutages) > 0 {
		snap.Outages.RecentOutages = append([]OutageRecord(nil), p.outages.RecentOutages...)
	}
	return snap
}

func (p *Prober) loadOutageState() {
	if p.cfg.StateFile == "" {
		return
	}
	raw, err := os.ReadFile(p.cfg.StateFile)
	if err != nil {
		return
	}
	var state OutageState
	if err := json.Unmarshal(raw, &state); err != nil {
		return
	}
	p.outages = state
}

func (p *Prober) saveOutageStateLocked() {
	if p.cfg.StateFile == "" {
		return
	}
	data, err := json.MarshalIndent(p.outages, "", "  ")
	if err != nil {
		return
	}
	dir := filepath.Dir(p.cfg.StateFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp := p.cfg.StateFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, p.cfg.StateFile)
}

func defaultDNSLookup(ctx context.Context, resolver, domain string) (time.Duration, error) {
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "udp", net.JoinHostPort(resolver, "53"))
		},
	}
	start := time.Now()
	addrs, err := r.LookupHost(ctx, domain)
	elapsed := time.Since(start)
	if err != nil {
		return elapsed, err
	}
	if len(addrs) == 0 {
		return elapsed, fmt.Errorf("dns resolver %s returned no addresses for %s", resolver, domain)
	}
	return elapsed, nil
}

func defaultHTTPSCheck(ctx context.Context, urlStr string) (ttfb, total time.Duration, statusCode int, colo string, err error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	client := &http.Client{
		Timeout:   httpsProbeTimeout,
		Transport: transport,
	}

	var start time.Time
	var firstByte time.Time
	trace := &httptrace.ClientTrace{
		GotFirstResponseByte: func() {
			if firstByte.IsZero() {
				firstByte = time.Now()
			}
		},
	}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, urlStr, nil)
	if err != nil {
		return 0, 0, 0, "", err
	}
	start = time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, time.Since(start), 0, "", err
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
	total = time.Since(start)
	if !firstByte.IsZero() {
		ttfb = firstByte.Sub(start)
	} else {
		ttfb = total
	}
	if readErr != nil {
		return ttfb, total, resp.StatusCode, "", readErr
	}
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, "colo=") {
			colo = strings.TrimSpace(strings.TrimPrefix(line, "colo="))
			break
		}
	}
	return ttfb, total, resp.StatusCode, colo, nil
}
