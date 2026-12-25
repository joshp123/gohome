package p1_homewizard

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/joshp123/gohome/internal/core"
	"github.com/prometheus/client_golang/prometheus"
)

func metricDesc(name, help string, labels ...string) *prometheus.Desc {
	return prometheus.NewDesc("gohome_p1_homewizard_"+name, help, labels, nil)
}

// dataMetrics are the readings taken straight from /api/v1/data.
var dataMetrics = []struct {
	desc    *prometheus.Desc
	reading func(Data) *float64
}{
	{metricDesc("wifi_strength_percent", "Wi-Fi signal strength in percent"), func(data Data) *float64 { return data.WifiStrengthPercent }},
	{metricDesc("active_power_w", "Active power (net) in watts"), func(data Data) *float64 { return data.ActivePowerW }},
	{metricDesc("active_power_l1_w", "Active power L1 in watts"), func(data Data) *float64 { return data.ActivePowerL1W }},
	{metricDesc("active_current_a", "Active current in amps"), func(data Data) *float64 { return data.ActiveCurrentA }},
	{metricDesc("active_current_l1_a", "Active current L1 in amps"), func(data Data) *float64 { return data.ActiveCurrentL1A }},
	{metricDesc("total_import_kwh", "Total imported energy (kWh)"), func(data Data) *float64 { return data.TotalImportKWh }},
	{metricDesc("total_import_t1_kwh", "Total imported energy tariff 1 (kWh)"), func(data Data) *float64 { return data.TotalImportT1KWh }},
	{metricDesc("total_import_t2_kwh", "Total imported energy tariff 2 (kWh)"), func(data Data) *float64 { return data.TotalImportT2KWh }},
	{metricDesc("total_export_kwh", "Total exported energy (kWh)"), func(data Data) *float64 { return data.TotalExportKWh }},
	{metricDesc("total_export_t1_kwh", "Total exported energy tariff 1 (kWh)"), func(data Data) *float64 { return data.TotalExportT1KWh }},
	{metricDesc("total_export_t2_kwh", "Total exported energy tariff 2 (kWh)"), func(data Data) *float64 { return data.TotalExportT2KWh }},
	{metricDesc("voltage_sag_l1_count", "Voltage sag count L1"), func(data Data) *float64 { return data.VoltageSagL1Count }},
	{metricDesc("voltage_swell_l1_count", "Voltage swell count L1"), func(data Data) *float64 { return data.VoltageSwellL1Count }},
	{metricDesc("any_power_fail_count", "Total power fail count"), func(data Data) *float64 { return data.AnyPowerFailCount }},
	{metricDesc("long_power_fail_count", "Long power fail count"), func(data Data) *float64 { return data.LongPowerFailCount }},
}

var (
	activeTariffDesc             = metricDesc("active_tariff", "Active tariff (1 or 2)")
	importPowerDesc              = metricDesc("import_power_w", "Instant import power in watts (from telegram)")
	exportPowerDesc              = metricDesc("export_power_w", "Instant export power in watts (from telegram)")
	lastPowerFailureTimeDesc     = metricDesc("last_power_failure_timestamp_seconds", "Restoration timestamp of the latest long power failure from DSMR 1-0:99.97.0 (epoch seconds)")
	lastPowerFailureDurationDesc = metricDesc("last_power_failure_duration_seconds", "Duration of the latest long power failure from DSMR 1-0:99.97.0 (seconds)")
	tariffImportT1Desc           = metricDesc("tariff_import_t1_eur_per_kwh", "Configured import tariff 1 (EUR/kWh)")
	tariffImportT2Desc           = metricDesc("tariff_import_t2_eur_per_kwh", "Configured import tariff 2 (EUR/kWh)")
	tariffExportT1Desc           = metricDesc("tariff_export_t1_eur_per_kwh", "Configured export tariff 1 (EUR/kWh)")
	tariffExportT2Desc           = metricDesc("tariff_export_t2_eur_per_kwh", "Configured export tariff 2 (EUR/kWh)")
	costConfiguredDesc           = metricDesc("cost_configured", "Whether cost tariffs are configured (1=yes, 0=no)")
	importCostDesc               = metricDesc("total_import_cost_eur", "Total import cost (EUR)")
	exportCreditDesc             = metricDesc("total_export_credit_eur", "Total export credit (EUR)")
	totalCostDesc                = metricDesc("total_cost_eur", "Total net cost (EUR)")
	lastUpdateDesc               = metricDesc("last_update_timestamp_seconds", "Last update timestamp (epoch seconds)")
	lastSuccessDesc              = metricDesc("last_success_timestamp_seconds", "Last successful scrape timestamp (epoch seconds)")
	scrapeSuccessDesc            = metricDesc("scrape_success", "Last scrape success (1=ok, 0=error)")
	telegramSuccessDesc          = metricDesc("telegram_success", "Last telegram parse success (1=ok, 0=error)")
	powerFailureDurationDesc     = metricDesc("power_failure_duration_seconds", "Duration of a long power failure from the DSMR 1-0:99.97.0 event log, timestamped at restoration (seconds)")
	deviceInfoDesc               = metricDesc("info", "P1 Homewizard meter and dongle firmware metadata", "firmware", "smr_version", "meter_model")
)

// MetricsCollector reads the meter at every scrape.
type MetricsCollector struct {
	client  *Client
	tariffs Tariffs

	mu             sync.Mutex
	lastSuccess    time.Time
	firmware       string
	firmwareReadAt time.Time
}

func NewMetricsCollector(client *Client, tariffs Tariffs) *MetricsCollector {
	return &MetricsCollector{client: client, tariffs: tariffs}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, metric := range dataMetrics {
		ch <- metric.desc
	}
	for _, desc := range []*prometheus.Desc{activeTariffDesc, importPowerDesc, exportPowerDesc, lastPowerFailureTimeDesc, lastPowerFailureDurationDesc, tariffImportT1Desc, tariffImportT2Desc, tariffExportT1Desc, tariffExportT2Desc, costConfiguredDesc, importCostDesc, exportCreditDesc, totalCostDesc, lastUpdateDesc, lastSuccessDesc, scrapeSuccessDesc, telegramSuccessDesc, powerFailureDurationDesc, deviceInfoDesc} {
		ch <- desc
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	emit := func(desc *prometheus.Desc, value float64) {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value)
	}

	data, err := c.client.Data(ctx)
	emit(scrapeSuccessDesc, core.BoolMetricValue(err == nil))
	if err == nil {
		c.lastSuccess = time.Now()
	}
	if !c.lastSuccess.IsZero() {
		emit(lastSuccessDesc, float64(c.lastSuccess.Unix()))
	}
	if err != nil {
		log.Printf("p1_homewizard source read failed: %v", err)
		return
	}
	for _, metric := range dataMetrics {
		core.EmitMetricIfPresent(ch, metric.desc, prometheus.GaugeValue, metric.reading(data))
	}
	core.EmitMetricIfPresent(ch, activeTariffDesc, prometheus.GaugeValue, data.ActiveTariff)
	c.collectCosts(ch, data)
	c.collectTelegram(ctx, ch)
	c.collectInfo(ctx, ch, data)
}

func (c *MetricsCollector) collectCosts(ch chan<- prometheus.Metric, data Data) {
	configured := c.tariffs.Configured()
	ch <- prometheus.MustNewConstMetric(costConfiguredDesc, prometheus.GaugeValue, core.BoolMetricValue(configured))
	if !configured {
		return
	}
	core.EmitMetricIfPresent(ch, tariffImportT1Desc, prometheus.GaugeValue, &c.tariffs.ImportT1EurPerKWh)
	core.EmitMetricIfPresent(ch, tariffImportT2Desc, prometheus.GaugeValue, &c.tariffs.ImportT2EurPerKWh)
	core.EmitMetricIfPresent(ch, tariffExportT1Desc, prometheus.GaugeValue, &c.tariffs.ExportT1EurPerKWh)
	core.EmitMetricIfPresent(ch, tariffExportT2Desc, prometheus.GaugeValue, &c.tariffs.ExportT2EurPerKWh)
	importCost, exportCredit, totalCost := costBreakdown(data, c.tariffs)
	core.EmitMetricIfPresent(ch, importCostDesc, prometheus.GaugeValue, importCost)
	core.EmitMetricIfPresent(ch, exportCreditDesc, prometheus.GaugeValue, exportCredit)
	core.EmitMetricIfPresent(ch, totalCostDesc, prometheus.GaugeValue, totalCost)
}

func (c *MetricsCollector) collectTelegram(ctx context.Context, ch chan<- prometheus.Metric) {
	emit := func(desc *prometheus.Desc, value float64) {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value)
	}
	telegram, err := c.client.TelegramMetrics(ctx)
	emit(telegramSuccessDesc, core.BoolMetricValue(err == nil))
	if err != nil {
		log.Printf("p1_homewizard telegram read failed: %v", err)
		return
	}
	core.EmitMetricIfPresent(ch, importPowerDesc, prometheus.GaugeValue, telegram.ImportPowerW)
	core.EmitMetricIfPresent(ch, exportPowerDesc, prometheus.GaugeValue, telegram.ExportPowerW)
	if telegram.Timestamp != nil {
		emit(lastUpdateDesc, float64(telegram.Timestamp.Unix()))
	}
	if len(telegram.PowerFailureEvents) == 0 {
		return
	}
	// One scrape may send a series only once per time.
	seen := map[int64]bool{}
	latest := telegram.PowerFailureEvents[0]
	for _, failure := range telegram.PowerFailureEvents {
		if failure.RestoredAt.After(latest.RestoredAt) {
			latest = failure
		}
		if restored := failure.RestoredAt.Unix(); !seen[restored] {
			seen[restored] = true
			ch <- prometheus.NewMetricWithTimestamp(failure.RestoredAt, prometheus.MustNewConstMetric(powerFailureDurationDesc, prometheus.GaugeValue, failure.DurationSeconds))
		}
	}
	emit(lastPowerFailureTimeDesc, float64(latest.RestoredAt.Unix()))
	emit(lastPowerFailureDurationDesc, latest.DurationSeconds)
}

// collectInfo asks the dongle for its firmware version at most once an hour.
func (c *MetricsCollector) collectInfo(ctx context.Context, ch chan<- prometheus.Metric, data Data) {
	if time.Since(c.firmwareReadAt) >= time.Hour {
		info, err := c.client.Info(ctx)
		if err != nil {
			log.Printf("p1_homewizard info read failed: %v", err)
		} else {
			c.firmware, c.firmwareReadAt = info.Firmware, time.Now()
		}
	}
	if c.firmwareReadAt.IsZero() {
		return
	}
	smrVersion, meterModel := 0, ""
	if data.SMRVersion != nil {
		smrVersion = int(*data.SMRVersion)
	}
	if data.MeterModel != nil {
		meterModel = *data.MeterModel
	}
	ch <- prometheus.MustNewConstMetric(deviceInfoDesc, prometheus.GaugeValue, 1, c.firmware, strconv.Itoa(smrVersion), meterModel)
}

// costBreakdown leaves out an amount when a register it needs is missing.
func costBreakdown(data Data, tariffs Tariffs) (importCostEUR, exportCreditEUR, totalCostEUR *float64) {
	importCostEUR = tariffAmount(data.TotalImportT1KWh, tariffs.ImportT1EurPerKWh, data.TotalImportT2KWh, tariffs.ImportT2EurPerKWh)
	exportCreditEUR = tariffAmount(data.TotalExportT1KWh, tariffs.ExportT1EurPerKWh, data.TotalExportT2KWh, tariffs.ExportT2EurPerKWh)
	if importCostEUR != nil && exportCreditEUR != nil {
		total := *importCostEUR - *exportCreditEUR
		totalCostEUR = &total
	}
	return importCostEUR, exportCreditEUR, totalCostEUR
}

// tariffAmount needs a register only when its tariff is not zero: some meters have one tariff.
func tariffAmount(t1KWh *float64, t1EurPerKWh float64, t2KWh *float64, t2EurPerKWh float64) *float64 {
	amount := 0.0
	if t1EurPerKWh != 0 {
		if t1KWh == nil {
			return nil
		}
		amount += *t1KWh * t1EurPerKWh
	}
	if t2EurPerKWh != 0 {
		if t2KWh == nil {
			return nil
		}
		amount += *t2KWh * t2EurPerKWh
	}
	return &amount
}
