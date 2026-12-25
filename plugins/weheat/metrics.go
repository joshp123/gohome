package weheat

import (
	"context"
	"fmt"
	"log"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/joshp123/gohome/internal/core"
	weheatv1 "github.com/joshp123/gohome/proto/gen/plugins/weheat/v1"
	weheatapi "github.com/joshp123/weheat-golang"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	logFetchInterval    = 15 * time.Second
	energyFetchInterval = 5 * time.Minute
)

var heatPumpLabels = []string{"heat_pump_id", "serial_number", "name", "model"}

func heatPumpMetric(name, help string) *prometheus.Desc {
	return prometheus.NewDesc("gohome_weheat_"+name, help, heatPumpLabels, nil)
}

func energyTotalMetric(name, help string) *prometheus.Desc {
	return heatPumpMetric("energy_"+name+"_kwh", help)
}

var (
	deviceStateMetric         = heatPumpMetric("device_state", "Vendor device lifecycle state code")
	deviceStatusMetric        = heatPumpMetric("device_status", "Vendor device status code")
	lastUpdateMetric          = heatPumpMetric("last_update_timestamp_seconds", "Last update timestamp per heat pump (epoch seconds)")
	energyLogTimeBucketMetric = heatPumpMetric("energy_log_time_bucket_timestamp_seconds", "Latest energy log time bucket timestamp per heat pump (epoch seconds)")
)

var energyTotalMetrics = []struct {
	desc  *prometheus.Desc
	value func(*energyTotals) *float64
}{
	{energyTotalMetric("total_ein_heating", "Total energy input heating (kWh)"), func(t *energyTotals) *float64 { return t.TotalEInHeating }},
	{energyTotalMetric("total_ein_standby", "Total energy input standby (kWh)"), func(t *energyTotals) *float64 { return t.TotalEInStandby }},
	{energyTotalMetric("total_ein_dhw", "Total energy input DHW (kWh)"), func(t *energyTotals) *float64 { return t.TotalEInDHW }},
	{energyTotalMetric("total_ein_heating_defrost", "Total energy input heating defrost (kWh)"), func(t *energyTotals) *float64 { return t.TotalEInHeatingDefrost }},
	{energyTotalMetric("total_ein_dhw_defrost", "Total energy input DHW defrost (kWh)"), func(t *energyTotals) *float64 { return t.TotalEInDHWDefrost }},
	{energyTotalMetric("total_ein_cooling", "Total energy input cooling (kWh)"), func(t *energyTotals) *float64 { return t.TotalEInCooling }},
	{energyTotalMetric("total_eout_heating", "Total energy output heating (kWh)"), func(t *energyTotals) *float64 { return t.TotalEOutHeating }},
	{energyTotalMetric("total_eout_dhw", "Total energy output DHW (kWh)"), func(t *energyTotals) *float64 { return t.TotalEOutDHW }},
	{energyTotalMetric("total_eout_heating_defrost", "Total energy output heating defrost (kWh)"), func(t *energyTotals) *float64 { return t.TotalEOutHeatingDefrost }},
	{energyTotalMetric("total_eout_dhw_defrost", "Total energy output DHW defrost (kWh)"), func(t *energyTotals) *float64 { return t.TotalEOutDHWDefrost }},
	{energyTotalMetric("total_eout_cooling", "Total energy output cooling (kWh)"), func(t *energyTotals) *float64 { return t.TotalEOutCooling }},
	{energyTotalMetric("total_ein_iu_standby", "Indoor unit lifetime electrical energy (kWh) for standby"), func(t *energyTotals) *float64 { return t.TotalEInIUStandby }},
	{energyTotalMetric("total_ein_iu_heating", "Indoor unit lifetime electrical energy (kWh) for heating"), func(t *energyTotals) *float64 { return t.TotalEInIUHeating }},
	{energyTotalMetric("total_ein_iu_dhw", "Indoor unit lifetime electrical energy (kWh) for dhw"), func(t *energyTotals) *float64 { return t.TotalEInIUDhw }},
	{energyTotalMetric("total_ein_iu_heating_defrost", "Indoor unit lifetime electrical energy (kWh) for heating_defrost"), func(t *energyTotals) *float64 { return t.TotalEInIUHeatingDefrost }},
	{energyTotalMetric("total_ein_iu_dhw_defrost", "Indoor unit lifetime electrical energy (kWh) for dhw_defrost"), func(t *energyTotals) *float64 { return t.TotalEInIUDhwDefrost }},
	{energyTotalMetric("total_ein_iu_cooling", "Indoor unit lifetime electrical energy (kWh) for cooling"), func(t *energyTotals) *float64 { return t.TotalEInIUCooling }},
}

// The log metrics are named after the vendor's JSON fields, so a field added to the struct is exported.
var (
	latestLogMetrics = fieldMetrics(reflect.TypeFor[latestLog](), "log_", "Raw Weheat log field %s", "heatPumpId", "timestamp")
	energyLogMetrics = fieldMetrics(reflect.TypeFor[energyLog](), "energy_log_", "Weheat energy log field %s", "interval", "timeBucket")
)

type fieldMetric struct {
	index    int
	jsonName string
	desc     *prometheus.Desc
}

func fieldMetrics(source reflect.Type, prefix, help string, skip ...string) []fieldMetric {
	var metrics []fieldMetric
	for i := range source.NumField() {
		jsonName, _, _ := strings.Cut(source.Field(i).Tag.Get("json"), ",")
		if slices.Contains(skip, jsonName) {
			continue
		}
		name := prefix + toSnake(jsonName)
		if jsonName == "lastCoolingTime" {
			name += "_timestamp_seconds"
		}
		metrics = append(metrics, fieldMetric{index: i, jsonName: jsonName, desc: heatPumpMetric(name, fmt.Sprintf(help, jsonName))})
	}
	return metrics
}

// sourceHealth is one of Weheat's three reads: the latest log, the lifetime totals and the hourly energy log.
type sourceHealth struct {
	success     *prometheus.Desc
	lastSuccess *prometheus.Desc
	lastReadAt  time.Time
}

func newSourceHealth(prefix, name string) *sourceHealth {
	return &sourceHealth{
		success:     prometheus.NewDesc("gohome_weheat_"+prefix+"scrape_success", "Last "+name+"scrape success (1=ok, 0=error)", nil, nil),
		lastSuccess: prometheus.NewDesc("gohome_weheat_"+prefix+"last_success_timestamp_seconds", "Last successful "+name+"scrape timestamp (epoch seconds)", nil, nil),
	}
}

// emit reports the read, which is good when every heat pump gave one; oldestReadAt is the oldest of them.
func (h *sourceHealth) emit(ch chan<- prometheus.Metric, good bool, oldestReadAt time.Time) {
	if good {
		h.lastReadAt = oldestReadAt
	}
	ch <- prometheus.MustNewConstMetric(h.success, prometheus.GaugeValue, core.BoolMetricValue(good))
	if !h.lastReadAt.IsZero() {
		ch <- prometheus.MustNewConstMetric(h.lastSuccess, prometheus.GaugeValue, float64(h.lastReadAt.Unix()))
	}
}

// cachedReads keeps the last answer per heat pump, nil when it failed, so that a scrape within maxAge asks nothing.
type cachedReads[T any] struct {
	name   string
	maxAge time.Duration
	reads  map[string]cachedRead[T]
}

type cachedRead[T any] struct {
	value  *T
	readAt time.Time
}

func newCachedReads[T any](name string, maxAge time.Duration) cachedReads[T] {
	return cachedReads[T]{name: name, maxAge: maxAge, reads: map[string]cachedRead[T]{}}
}

func (c cachedReads[T]) get(heatPumpID string, read func() (*T, error)) cachedRead[T] {
	if last, ok := c.reads[heatPumpID]; ok && time.Since(last.readAt) < c.maxAge {
		return last
	}
	value, err := read()
	if err != nil {
		log.Printf("weheat %s read failed: %v", c.name, err)
		value = nil
	}
	c.reads[heatPumpID] = cachedRead[T]{value: value, readAt: time.Now()}
	return c.reads[heatPumpID]
}

// MetricsCollector collects Weheat metrics.
type MetricsCollector struct {
	client *Client

	mu              sync.Mutex // guards everything below
	logHealth       *sourceHealth
	energyHealth    *sourceHealth
	energyLogHealth *sourceHealth

	pumps       []weheatapi.ReadAllHeatPump
	pumpsReadAt time.Time
	latestLogs  cachedReads[latestLog]
	totals      cachedReads[energyTotals]
	energyLogs  cachedReads[energyLog]
}

func NewMetricsCollector(client *Client) *MetricsCollector {
	return &MetricsCollector{
		client:          client,
		logHealth:       newSourceHealth("", ""),
		energyHealth:    newSourceHealth("energy_", "energy "),
		energyLogHealth: newSourceHealth("energy_log_", "energy log "),
		latestLogs:      newCachedReads[latestLog]("latest log", logFetchInterval),
		totals:          newCachedReads[energyTotals]("energy totals", energyFetchInterval),
		energyLogs:      newCachedReads[energyLog]("energy log", energyFetchInterval),
	}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{deviceStateMetric, deviceStatusMetric, lastUpdateMetric, energyLogTimeBucketMetric} {
		ch <- desc
	}
	for _, metric := range energyTotalMetrics {
		ch <- metric.desc
	}
	for _, metric := range slices.Concat(latestLogMetrics, energyLogMetrics) {
		ch <- metric.desc
	}
	for _, health := range []*sourceHealth{c.logHealth, c.energyHealth, c.energyLogHealth} {
		ch <- health.success
		ch <- health.lastSuccess
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pumps, err := c.heatPumps(ctx)
	if err != nil {
		log.Printf("weheat heat pump list read failed: %v", err)
	}
	logsGood, totalsGood, energyLogsGood := len(pumps) > 0, len(pumps) > 0, len(pumps) > 0
	now := time.Now()
	oldestLog, oldestTotals, oldestEnergyLog := now, now, now

	for _, pump := range pumps {
		labels := []string{pump.ID, pump.SerialNumber, stringOrEmpty(pump.Name), modelName(pump.Model)}
		gauge := func(desc *prometheus.Desc, value float64) {
			ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value, labels...)
		}
		gauge(deviceStateMetric, float64(pump.State))
		if pump.Status != nil {
			gauge(deviceStatusMetric, float64(*pump.Status))
		}

		latest := c.latestLogs.get(pump.ID, func() (*latestLog, error) { return c.recentLog(ctx, pump.ID) })
		if latest.value == nil {
			logsGood = false
		} else {
			oldestLog = earlier(oldestLog, latest.readAt)
			gauge(lastUpdateMetric, float64(latest.value.Timestamp.Unix()))
			emitLatestLog(ch, latest.value, labels)
		}

		totals := c.totals.get(pump.ID, func() (*energyTotals, error) { return c.client.EnergyTotals(ctx, pump.ID) })
		if totals.value == nil {
			totalsGood = false
		} else {
			oldestTotals = earlier(oldestTotals, totals.readAt)
			for _, metric := range energyTotalMetrics {
				core.EmitMetricIfPresent(ch, metric.desc, prometheus.GaugeValue, metric.value(totals.value), labels...)
			}
		}

		energy := c.energyLogs.get(pump.ID, func() (*energyLog, error) { return c.latestEnergyLog(ctx, pump.ID) })
		if energy.value == nil {
			energyLogsGood = false
		} else {
			oldestEnergyLog = earlier(oldestEnergyLog, energy.readAt)
			gauge(energyLogTimeBucketMetric, float64(energy.value.TimeBucket.Unix()))
			emitEnergyLog(ch, energy.value, labels)
		}
	}

	c.logHealth.emit(ch, logsGood, oldestLog)
	c.energyHealth.emit(ch, totalsGood, oldestTotals)
	c.energyLogHealth.emit(ch, energyLogsGood, oldestEnergyLog)
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func (c *MetricsCollector) heatPumps(ctx context.Context) ([]weheatapi.ReadAllHeatPump, error) {
	if time.Since(c.pumpsReadAt) < logFetchInterval && len(c.pumps) > 0 {
		return c.pumps, nil
	}
	pumps, err := c.client.ListHeatPumps(ctx, nil)
	if err != nil {
		return nil, err
	}
	c.pumps, c.pumpsReadAt = pumps, time.Now()
	return pumps, nil
}

func (c *MetricsCollector) recentLog(ctx context.Context, heatPumpID string) (*latestLog, error) {
	entry, err := c.client.LatestLog(ctx, heatPumpID)
	if err != nil {
		return nil, err
	}
	if time.Since(entry.Timestamp) > 5*time.Minute || (entry.IsOnline != nil && !*entry.IsOnline) {
		return nil, fmt.Errorf("heat pump has no recent online observation (last at %s)", entry.Timestamp.Format(time.RFC3339))
	}
	return entry, nil
}

func (c *MetricsCollector) latestEnergyLog(ctx context.Context, heatPumpID string) (*energyLog, error) {
	end := time.Now()
	entries, err := c.client.EnergyLogs(ctx, heatPumpID, &weheatv1.HistoryQuery{
		StartTime: timestamppb.New(end.Add(-48 * time.Hour)),
		EndTime:   timestamppb.New(end),
		Interval:  string(weheatapi.EnergyIntervalHour),
	})
	if err != nil {
		return nil, err
	}
	var latest *energyLog
	for i, entry := range entries {
		if entry.TimeBucket != nil && (latest == nil || entry.TimeBucket.After(*latest.TimeBucket)) {
			latest = &entries[i]
		}
	}
	if latest == nil || time.Since(*latest.TimeBucket) > 2*time.Hour {
		return nil, fmt.Errorf("no energy bucket from the last two hours")
	}
	return latest, nil
}

func emitLatestLog(ch chan<- prometheus.Metric, entry *latestLog, labels []string) {
	for _, metric := range latestLogMetrics {
		value, ok := fieldValue(reflect.ValueOf(entry).Elem().Field(metric.index))
		if !ok || thermostatFields[metric.jsonName] && value == thermostatNoReading || flowFields[metric.jsonName] && value == flowNoReading {
			continue
		}
		ch <- prometheus.MustNewConstMetric(metric.desc, prometheus.GaugeValue, value, labels...)
	}
}

func emitEnergyLog(ch chan<- prometheus.Metric, entry *energyLog, labels []string) {
	for _, metric := range energyLogMetrics {
		if value, ok := fieldValue(reflect.ValueOf(entry).Elem().Field(metric.index)); ok {
			ch <- prometheus.MustNewConstMetric(metric.desc, prometheus.GaugeValue, value, labels...)
		}
	}
}

// Weheat reports -1 for the room thermostat's temperature and target while it has no reading
// from the thermostat (observed in short bursts, jumping from 20.9 and 22 °C straight to -1).
// Air temperatures pass through -1 for real, so the rule applies only to these fields.
const thermostatNoReading = -1

var thermostatFields = map[string]bool{"tRoom": true, "tRoomTarget": true}

// Weheat reports 255 (0xFF) for pump flow percentage when a pump channel is idle/unreported.
const flowNoReading = 255

var flowFields = map[string]bool{"dhwFlow": true, "centralHeatingFlow": true}

// fieldValue reads a nullable reading.
func fieldValue(field reflect.Value) (float64, bool) {
	switch value := field.Interface().(type) {
	case *int:
		if value != nil {
			return float64(*value), true
		}
	case *float64:
		if value != nil {
			return *value, true
		}
	case *bool:
		if value != nil {
			return core.BoolMetricValue(*value), true
		}
	case *time.Time:
		if value != nil {
			return float64(value.Unix()), true
		}
	}
	return 0, false
}

func toSnake(value string) string {
	var out []rune
	var prevLower bool
	for i, r := range value {
		isUpper := unicode.IsUpper(r)
		if i > 0 && isUpper && prevLower {
			out = append(out, '_')
		}
		out = append(out, unicode.ToLower(r))
		prevLower = !isUpper
	}
	return string(out)
}

func stringOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func modelName(model *weheatapi.HeatPumpModel) string {
	if model == nil {
		return ""
	}
	return weheatapi.HeatPumpModelName(*model)
}
